package middleware

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go-zero-admin/application/admin/api/internal/svc"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/profileservice"
	"go-zero-admin/pkg/jwtx"
	"google.golang.org/grpc"
)

type auditTestProfileService struct {
	profileservice.ProfileService
	calls int
}

func (s *auditTestProfileService) GetAccessContext(_ context.Context, req *adminpb.GetAccessContextRequest, _ ...grpc.CallOption) (*adminpb.GetAccessContextResponse, error) {
	s.calls++
	return &adminpb.GetAccessContextResponse{UserId: req.UserId, Username: "admin", Status: 1, DeptId: 1, DepartmentIds: []int64{1, 2}, PolicyRevision: 3}, nil
}

func TestRequireRoleActorRecordsSelectedDepartment(t *testing.T) {
	address := os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if address == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_REDIS")
	}
	client := goredis.NewClient(&goredis.Options{Addr: address})
	defer client.Close()
	store := jwtx.NewSessionStore(client, fmt.Sprintf("middleware-audit-test-%d", time.Now().UnixNano()))
	ctx := t.Context()
	session, _, err := store.Create(ctx, 1, "admin", 1, "127.0.0.1", "test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer store.RevokeAll(ctx, 1)
	token, err := jwtx.GenerateSessionAccessToken("audit-test-secret", session, 3600)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/v1/sys/profile", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Dept-Id", "2")
	req = req.WithContext(context.WithValue(req.Context(), auditContextKey, &auditState{}))
	policy, err := svc.NewPolicy(&adminpb.ListPoliciesResponse{Revision: 3, Rules: []*adminpb.PolicyRule{
		{Ptype: "p", V0: "super_admin", V1: "*", V2: "/v1/sys/profile", V3: "GET"},
		{Ptype: "g", V0: "user:1", V1: "super_admin", V2: "dept:2"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	profiles := &auditTestProfileService{}
	a := NewAuthority("audit-test-secret", store, profiles, func(_ context.Context, rev int64) (*svc.Policy, error) {
		if rev != 3 {
			t.Error("策略版本丢失")
		}
		return policy, nil
	})
	var deptID int64
	handler := a.Handle(func(w http.ResponseWriter, r *http.Request) {
		if PolicyFromContext(r.Context()) != policy {
			t.Error("业务鉴权未沿用入口策略")
		}
		deptID = ActorFromContext(r.Context()).DeptId
		w.WriteHeader(http.StatusNoContent)
	})
	recorder := httptest.NewRecorder()
	handler(recorder, req)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("请求未通过鉴权: %d body=%s", recorder.Code, recorder.Body.String())
	}
	if profiles.calls != 1 {
		t.Fatalf("应只调用一次身份 RPC: %d", profiles.calls)
	}
	if deptID != 2 {
		t.Fatalf("实际选择部门错误: %d", deptID)
	}
	if got := req.Context().Value(auditContextKey).(*auditState).deptId; got != 2 {
		t.Fatalf("审计未记录实际选择部门: %d", got)
	}
}
