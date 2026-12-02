package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/casbinauth"
	"go-zero-admin/pkg/jwtx"
	"google.golang.org/grpc"
)

type auditTestProfileService struct{}

func (auditTestProfileService) GetProfile(context.Context, *adminpb.GetProfileRequest, ...grpc.CallOption) (*adminpb.GetProfileResponse, error) {
	return &adminpb.GetProfileResponse{User: &adminpb.UserInfo{Id: 1, Username: "admin", Status: 1, DeptId: 1}}, nil
}

func (auditTestProfileService) UpdateProfile(context.Context, *adminpb.UpdateProfileRequest, ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	return &adminpb.NoDataResponse{}, nil
}

type auditTestDeptService struct{}

func (auditTestDeptService) GetMyDepts(context.Context, *adminpb.GetMyDeptsRequest, ...grpc.CallOption) (*adminpb.GetMyDeptsResponse, error) {
	return &adminpb.GetMyDeptsResponse{List: []*adminpb.DeptInfo{{Id: 1}, {Id: 2}}}, nil
}

func (auditTestDeptService) GetDepartmentDirectory(context.Context, *adminpb.GetDepartmentDirectoryRequest, ...grpc.CallOption) (*adminpb.GetDepartmentDirectoryResponse, error) {
	return &adminpb.GetDepartmentDirectoryResponse{}, nil
}

func (auditTestDeptService) GetDeptTree(context.Context, *adminpb.GetDeptTreeRequest, ...grpc.CallOption) (*adminpb.GetDeptTreeResponse, error) {
	return &adminpb.GetDeptTreeResponse{}, nil
}

func (auditTestDeptService) CreateDept(context.Context, *adminpb.CreateDeptRequest, ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	return &adminpb.NoDataResponse{}, nil
}

func (auditTestDeptService) UpdateDept(context.Context, *adminpb.UpdateDeptRequest, ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	return &adminpb.NoDataResponse{}, nil
}

func (auditTestDeptService) DeleteDept(context.Context, *adminpb.DeleteDeptRequest, ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	return &adminpb.NoDataResponse{}, nil
}

func TestRequireRoleActorRecordsSelectedDepartment(t *testing.T) {
	address := os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if address == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_REDIS")
	}
	client := goredis.NewClient(&goredis.Options{Addr: address})
	defer client.Close()
	store := jwtx.NewSessionStore(client, "middleware-audit-test")
	ctx := context.Background()
	session, _, err := store.Create(ctx, 1, "admin", 1, "127.0.0.1", "test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.RevokeAll(ctx, 1) })
	token, err := jwtx.GenerateSessionAccessToken("audit-test-secret", session, 3600)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/v1/sys/profile", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Dept-Id", "2")
	req = req.WithContext(context.WithValue(req.Context(), auditContextKey, &auditState{}))
	holder, err := casbinauth.NewHolder([]casbinauth.PolicyRule{
		{Ptype: "p", V0: "super_admin", V1: "*", V2: "/v1/sys/profile", V3: "GET"},
		{Ptype: "g", V0: "user:1", V1: "super_admin", V2: "dept:2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a := &Authority{sessions: store, profiles: auditTestProfileService{}, depts: auditTestDeptService{}, enforcer: holder, secret: "audit-test-secret"}
	var deptID int64
	handler := a.Handle(func(w http.ResponseWriter, r *http.Request) {
		deptID = ActorFromContext(r.Context()).DeptId
		w.WriteHeader(http.StatusNoContent)
	})
	recorder := httptest.NewRecorder()
	handler(recorder, req)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("请求未通过鉴权: %d body=%s", recorder.Code, recorder.Body.String())
	}
	if deptID != 2 {
		t.Fatalf("实际选择部门错误: %d", deptID)
	}
	if got := req.Context().Value(auditContextKey).(*auditState).deptId; got != 2 {
		t.Fatalf("审计未记录实际选择部门: %d", got)
	}
}
