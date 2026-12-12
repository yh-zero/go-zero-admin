package audit

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/auditservice"
)

type auditListStub struct{ auditservice.AuditService }

func (auditListStub) GetAuditLogList(context.Context, *adminpb.GetAuditLogListRequest, ...grpc.CallOption) (*adminpb.GetAuditLogListResponse, error) {
	dept, none := int64(42), int64(0)
	return &adminpb.GetAuditLogListResponse{List: []*adminpb.AuditLogInfo{
		{Id: 3, DeptId: &dept}, {Id: 2, DeptId: &none}, {Id: 1},
	}, Page: &adminpb.PageResponse{Total: 3}}, nil
}

func TestAuditCSVDepartment(t *testing.T) {
	server := &svc.ServiceContext{AuditRpc: auditListStub{}, Validator: svc.NewValidator()}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/sys/audit/export", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	ExportAuditLogsHandler(server)(rec, req)
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\uFEFF"))).ReadAll()
	if err != nil || rec.Code != http.StatusOK || len(records) != 4 || len(records[0]) != 14 || records[0][12] != "created_at" {
		t.Fatalf("审计 CSV 结构异常: %d %v", rec.Code, err)
	}
	for i, value := range []string{"dept_id", "42", "0", ""} {
		if records[i][13] != value {
			t.Fatalf("审计 CSV 第 %d 行部门不符", i)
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
		if actual := csvSafe(input); actual != expected {
			t.Errorf("csvSafe(%q)=%q, want %q", input, actual, expected)
		}
	}
}
