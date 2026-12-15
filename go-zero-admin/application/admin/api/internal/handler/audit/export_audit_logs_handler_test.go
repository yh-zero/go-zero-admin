package audit

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"go-zero-admin/application/admin/api/internal/logic/audit"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/auditservice"
	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/pkg/xerr"
)

type auditExportStub struct {
	auditservice.AuditService
	grpc.ClientStream
	ctx              context.Context
	in               *adminpb.GetAuditLogListRequest
	batches          []*adminpb.GetAuditLogListResponse
	openErr, recvErr error
}

func (s *auditExportStub) ExportAuditLogs(ctx context.Context, in *adminpb.GetAuditLogListRequest, _ ...grpc.CallOption) (adminpb.AuditService_ExportAuditLogsClient, error) {
	s.ctx, s.in = ctx, in
	return s, s.openErr
}

func (s *auditExportStub) Recv() (*adminpb.GetAuditLogListResponse, error) {
	if len(s.batches) == 0 {
		if s.recvErr != nil {
			return nil, s.recvErr
		}
		return nil, io.EOF
	}
	resp := s.batches[0]
	s.batches = s.batches[1:]
	return resp, nil
}

func requestAuditCSV(t *testing.T, client *auditExportStub, body string) *httptest.ResponseRecorder {
	t.Helper()
	server := &svc.ServiceContext{AuditRpc: client, Validator: svc.NewValidator()}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/sys/audit/export", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	ExportAuditLogsHandler(server)(rec, req)
	if client.ctx != nil && client.ctx.Err() == nil {
		t.Fatal("导出结束后未释放 RPC 流")
	}
	return rec
}

func TestAuditCSVDepartment(t *testing.T) {
	dept, none := int64(42), int64(0)
	client := &auditExportStub{batches: []*adminpb.GetAuditLogListResponse{
		{Page: &adminpb.PageResponse{Total: 3}, List: []*adminpb.AuditLogInfo{
			{Id: 3, DeptId: &dept, Username: "  =name", ErrorMsg: "第一行,\n\"第二行\"", CreatedAt: 1},
			{Id: 2, DeptId: &none},
		}},
		{Page: &adminpb.PageResponse{Total: 3}, List: []*adminpb.AuditLogInfo{{Id: 1}}},
	}}
	rec := requestAuditCSV(t, client, `{"page":2,"page_size":1,"module":"sys","action":"write","user_id":7,"result":1,
		"username":"test","method":"POST","path":"/audit","ip":"127.0.0.1","start_time":1,"end_time":2,
		"min_duration_ms":3,"max_duration_ms":4}`)
	if !proto.Equal(client.in, &adminpb.GetAuditLogListRequest{
		Module: "sys", Action: "write", UserId: 7, Result: 1, Username: "test", Method: "POST", Path: "/audit", Ip: "127.0.0.1",
		StartTime: 1, EndTime: 2, MinDurationMs: 3, MaxDurationMs: 4,
	}) {
		t.Fatal("导出必须复用全部列表筛选条件并忽略分页")
	}
	if !strings.HasPrefix(rec.Body.String(), "\uFEFF") || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatal("审计 CSV 缺少 BOM 或响应类型不符")
	}
	disposition, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != "audit-logs.csv" {
		t.Fatalf("审计 CSV 下载文件名无效 %v", err)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\uFEFF"))).ReadAll()
	if err != nil || rec.Code != http.StatusOK || len(records) != 4 || !slices.Equal(records[0], exportcsv.AuditHeader()) {
		t.Fatalf("审计 CSV 结构异常: %d %v", rec.Code, err)
	}
	if records[1][2] != "'  =name" || records[1][8] != "第一行,\n\"第二行\"" || records[1][12] != "1970-01-01 08:00:01" {
		t.Fatal("审计 CSV 转义或东八区时间不符")
	}
	for i, value := range []string{"dept_id", "42", "0", ""} {
		if records[i][13] != value {
			t.Fatalf("审计 CSV 第 %d 行部门不符", i)
		}
	}
}

func TestAuditCSVEmpty(t *testing.T) {
	rec := requestAuditCSV(t, &auditExportStub{}, "{}")
	if rec.Body.String() != "\uFEFF"+strings.Join(exportcsv.AuditHeader(), ",")+"\n" {
		t.Fatal("无匹配记录时应只返回带 BOM 的表头")
	}
}

func TestAuditCSVStreamDeadline(t *testing.T) {
	client := &auditExportStub{}
	server := &svc.ServiceContext{AuditRpc: client, Validator: svc.NewValidator()}
	server.Config.AdminRpc.Timeout = 2000
	parent, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for _, ctx := range []context.Context{t.Context(), parent} {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/sys/audit/export", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		start := time.Now()
		ExportAuditLogsHandler(server)(httptest.NewRecorder(), req)
		deadline, ok := client.ctx.Deadline()
		if !ok || client.ctx.Err() != context.Canceled {
			t.Fatal("流式导出应设置 RPC 截止时间，完成后立即释放")
		}
		if caller, ok := ctx.Deadline(); ok {
			if !deadline.Equal(caller) {
				t.Fatal("不能延长调用方较短的截止时间")
			}
		} else if deadline.Before(start.Add(2*time.Second)) || deadline.After(time.Now().Add(2*time.Second)) {
			t.Fatal("流式导出未遵循 AdminRpc 的超时预算")
		}
	}
}

func TestAuditCSVFailureBeforeHeaders(t *testing.T) {
	httpx.SetErrorHandlerCtx(xerr.Handler)
	t.Cleanup(func() { httpx.SetErrorHandlerCtx(nil) })
	batch := func(total int64) *adminpb.GetAuditLogListResponse {
		return &adminpb.GetAuditLogListResponse{Page: &adminpb.PageResponse{Total: total}, List: []*adminpb.AuditLogInfo{{Id: 1}}}
	}
	for _, tc := range []struct {
		name   string
		client auditExportStub
		code   uint32
	}{
		{"建立流失败", auditExportStub{openErr: status.Error(codes.Unavailable, "rpc")}, xerr.SERVER_COMMON_ERROR},
		{"业务错误", auditExportStub{recvErr: xerr.NewErrCode(xerr.DB_ERROR).GRPCStatus().Err()}, xerr.DB_ERROR},
		{"取消", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{batch(1)}, recvErr: context.Canceled}, xerr.REQUEST_CANCELED},
		{"超时", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{batch(1)}, recvErr: status.Error(codes.DeadlineExceeded, "rpc")}, xerr.REQUEST_TIMEOUT},
		{"行数超限", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{batch(10001)}}, xerr.REQUEST_PARAM_ERROR},
		{"提前结束", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{batch(2)}}, xerr.SERVER_COMMON_ERROR},
		{"总数变化", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{batch(2), batch(3)}}, xerr.SERVER_COMMON_ERROR},
		{"多余记录", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{batch(0)}}, xerr.SERVER_COMMON_ERROR},
		{"空记录", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{{Page: &adminpb.PageResponse{Total: 1}, List: []*adminpb.AuditLogInfo{nil}}}}, xerr.SERVER_COMMON_ERROR},
		{"缺少总数", auditExportStub{batches: []*adminpb.GetAuditLogListResponse{{}}}, xerr.SERVER_COMMON_ERROR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := requestAuditCSV(t, &tc.client, "{}")
			var response struct{ Code uint32 }
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Disposition") != "" || json.Unmarshal(rec.Body.Bytes(), &response) != nil || response.Code != tc.code {
				t.Fatalf("期望错误信封 %d，收到 %d", tc.code, response.Code)
			}
		})
	}
	client := &auditExportStub{}
	rec := requestAuditCSV(t, client, `{"page_size":101}`)
	if client.in != nil || !strings.Contains(rec.Body.String(), `"code":400`) {
		t.Fatal("校验失败必须在 RPC 之前拒绝")
	}
}

type auditCSVWriter struct{ writes int }

func (w *auditCSVWriter) Write(data []byte) (int, error) {
	w.writes++
	if w.writes == 1 {
		return len(data), nil
	}
	return 0, io.ErrClosedPipe
}

func TestAuditCSVWriteError(t *testing.T) {
	for _, value := range []string{"短字段", strings.Repeat("x", 8192)} {
		w := &auditCSVWriter{}
		if err := writeAuditCSV(w, []*adminpb.AuditLogInfo{{Username: value}}); !errors.Is(err, io.ErrClosedPipe) || w.writes != 2 {
			t.Fatal("CSV 写入或刷新失败须立即结束")
		}
	}
}

func TestCSVSafe(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1:A2)": "'=SUM(A1:A2)",
		"+cmd":        "'+cmd",
		"-cmd":        "'-cmd",
		"@cmd":        "'@cmd",
		"  =formula":  "'  =formula",
		"normal":      "normal",
		"/v1/sys":     "/v1/sys",
		"":            "",
	}
	for input, expected := range cases {
		if actual := exportcsv.Safe(input); actual != expected {
			t.Errorf("Safe(%q)=%q, want %q", input, actual, expected)
		}
	}
}

// 只测 API 收集已解码的 RPC 批次并写 CSV，排除数据库、网络与接收方缓冲的影响。
func BenchmarkAuditCSVExport(b *testing.B) {
	rows := make([]*adminpb.AuditLogInfo, exportcsv.MaxRows)
	agent := strings.Repeat("x", 512)
	for i := range rows {
		rows[i] = &adminpb.AuditLogInfo{Id: int64(len(rows) - i), UserId: 7, Username: "tester", Method: "POST", Path: "/audit", UserAgent: agent}
	}
	var batches []*adminpb.GetAuditLogListResponse
	for batch := range slices.Chunk(rows, 256) {
		batches = append(batches, &adminpb.GetAuditLogListResponse{Page: &adminpb.PageResponse{Total: int64(len(rows))}, List: batch})
	}
	client := &auditExportStub{}
	server := &svc.ServiceContext{AuditRpc: client, Validator: svc.NewValidator()}
	server.Config.AdminRpc.Timeout = 2000
	logic := audit.NewExportAuditLogsLogic(b.Context(), server)
	b.ReportAllocs()
	for b.Loop() {
		client.batches = batches
		records, err := logic.ExportAuditLogs(&types.GetAuditLogListReq{})
		if err != nil || len(records) != len(rows) {
			b.Fatalf("审计导出不完整 %d 行，错误 %v", len(records), err)
		}
		if err := writeAuditCSV(io.Discard, records); err != nil {
			b.Fatal(err)
		}
	}
}
