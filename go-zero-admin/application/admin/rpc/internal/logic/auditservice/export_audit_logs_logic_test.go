package auditservicelogic_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/logic/auditservice"
	"go-zero-admin/application/admin/rpc/internal/model"
	auditserver "go-zero-admin/application/admin/rpc/internal/server/auditservice"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

type auditSource struct {
	model.SysAuditLogModel
	rows, visited int
	walking       bool
	filter        model.AuditLogListFilter
	err           error
}

func (s *auditSource) WalkExportAudit(_ context.Context, f model.AuditLogListFilter, visit func(*model.AuditLogRow) error) error {
	s.filter, s.walking = f, true
	defer func() { s.walking = false }()
	agent := strings.Repeat("𠀀", 512)
	for id := s.rows; id > 0; id-- {
		s.visited++
		if err := visit(&model.AuditLogRow{
			Id: int64(id), DeptId: sql.NullInt64{Int64: 7, Valid: true}, UserAgent: agent,
		}); err != nil {
			return err
		}
	}
	return s.err
}

func TestExportAuditLogsLargeSnapshot(t *testing.T) {
	// 结果合计超过 4 MiB，默认 gRPC 接收上限下仍可逐批传输。
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	service := &svc.ServiceContext{SysAuditLogModel: &auditSource{rows: 10000}}
	adminpb.RegisterAuditServiceServer(server, auditserver.NewAuditServiceServer(service))
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	client, err := zrpc.NewClientWithTarget("passthrough:///audit", zrpc.WithDialOption(grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
		return listener.DialContext(ctx)
	})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Conn().Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stream, err := adminpb.NewAuditServiceClient(client.Conn()).ExportAuditLogs(ctx, &adminpb.GetAuditLogListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var seen int64
	var batches, size int
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetPage().GetTotal() != 10000 || len(resp.List) == 0 || proto.Size(resp) >= 2<<20 {
			t.Fatal("审计导出批次大小或总数不符")
		}
		batches++
		size += proto.Size(resp)
		for _, row := range resp.List {
			if row.Id != 10000-seen || row.GetDeptId() != 7 || len(row.UserAgent) != 2048 {
				t.Fatal("导出的顺序、部门或长字段不符")
			}
			seen++
		}
	}
	if seen != 10000 || size <= 4<<20 {
		t.Fatalf("大结果集不完整：%d 行，%d 字节", seen, size)
	}
	t.Logf("单次 RPC 导出 %d 行，共 %d 字节，分 %d 批接收", seen, size, batches)
}

type auditStream struct {
	grpc.ServerStream
	send func(*adminpb.GetAuditLogListResponse) error
}

func (s auditStream) Send(resp *adminpb.GetAuditLogListResponse) error { return s.send(resp) }

func TestExportAuditLogsBeforeSend(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source auditSource
		code   uint32
	}{
		{"超过上限", auditSource{rows: 10500}, xerr.REQUEST_PARAM_ERROR},
		{"无效筛选", auditSource{err: model.ErrInvalidAuditFilter}, xerr.REQUEST_PARAM_ERROR},
		{"快照提交失败", auditSource{rows: 500, err: errors.New("db")}, xerr.DB_ERROR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logic := auditservicelogic.NewExportAuditLogsLogic(t.Context(), &svc.ServiceContext{SysAuditLogModel: &tc.source})
			stream := auditStream{send: func(*adminpb.GetAuditLogListResponse) error {
				t.Fatal("快照未成功完成，不得发送部分结果")
				return nil
			}}
			err := logic.ExportAuditLogs(&adminpb.GetAuditLogListRequest{}, stream)
			code, msg, ok := xerr.FromGRPCError(err)
			if !ok || code != tc.code {
				t.Fatalf("预期业务错误 %d，收到 %v", tc.code, err)
			}
			if tc.source.rows > 10000 && (tc.source.visited != 10001 || msg != exportcsv.ErrTooManyRows.Error()) {
				t.Fatal("应在第 10001 行立即终止并提示缩小筛选范围")
			}
		})
	}
}

func TestExportAuditLogsStopSending(t *testing.T) {
	for _, want := range []error{io.ErrClosedPipe, context.Canceled} {
		ctx, cancel := context.WithCancel(t.Context())
		source := &auditSource{rows: 600}
		logic := auditservicelogic.NewExportAuditLogsLogic(ctx, &svc.ServiceContext{SysAuditLogModel: source})
		sent := 0
		stream := auditStream{send: func(*adminpb.GetAuditLogListResponse) error {
			if source.walking || source.visited != source.rows {
				t.Fatal("慢客户端不能占用快照事务")
			}
			sent++
			if want == context.Canceled {
				cancel()
				return nil
			}
			return want
		}}
		err := logic.ExportAuditLogs(&adminpb.GetAuditLogListRequest{Username: "audit", MinDurationMs: 7}, stream)
		cancel()
		if !errors.Is(err, want) || sent != 1 || source.filter != (model.AuditLogListFilter{Username: "audit", MinDurationMs: 7}) {
			t.Fatalf("筛选条件不符或未及时终止发送：%d 批，%v", sent, err)
		}
	}
}

func TestExportAuditLogsCancelWalk(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	source := &auditSource{rows: 600}
	logic := auditservicelogic.NewExportAuditLogsLogic(ctx, &svc.ServiceContext{SysAuditLogModel: source})
	err := logic.ExportAuditLogs(&adminpb.GetAuditLogListRequest{}, auditStream{})
	if !errors.Is(err, context.Canceled) || source.visited > 1 || source.walking {
		t.Fatal("取消请求须停止读取并释放事务")
	}
}
