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
	calls    int
	request  *adminpb.GetAccessContextRequest
	response *adminpb.GetAccessContextResponse
}

func (s *auditTestProfileService) GetAccessContext(_ context.Context, req *adminpb.GetAccessContextRequest, _ ...grpc.CallOption) (*adminpb.GetAccessContextResponse, error) {
	s.calls++
	s.request = req
	return s.response, nil
}

func newAuthorityTestSession(t *testing.T) (*jwtx.SessionStore, string) {
	t.Helper()
	address := os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if address == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_REDIS")
	}
	client := goredis.NewClient(&goredis.Options{Addr: address})
	store := jwtx.NewSessionStore(client, fmt.Sprintf("middleware-audit-test-%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = store.RevokeAll(context.Background(), 1)
		_ = store.Close()
	})
	ctx := t.Context()
	session, _, err := store.Create(ctx, 1, "admin", 1, "127.0.0.1", "test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwtx.GenerateSessionAccessToken("audit-test-secret", session, 3600)
	if err != nil {
		t.Fatal(err)
	}
	return store, token
}

func TestRequireRoleActorRecordsSelectedDepartment(t *testing.T) {
	store, token := newAuthorityTestSession(t)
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
	profiles := &auditTestProfileService{response: &adminpb.GetAccessContextResponse{
		UserId: 1, Username: "admin", Status: 1, DeptId: 1, DepartmentIds: []int64{1, 2}, PolicyRevision: 3,
	}}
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

func TestAuthorityProfileTrailingSlash(t *testing.T) {
	store, token := newAuthorityTestSession(t)
	const path = "/v1/sys/profile"
	policy, err := svc.NewPolicy(&adminpb.ListPoliciesResponse{Revision: 1, Rules: []*adminpb.PolicyRule{
		{Ptype: "g", V0: "user:1", V1: "member", V2: "*"},
		{Ptype: "p", V0: "member", V1: "dept:1", V2: path, V3: "GET"},
		{Ptype: "p", V0: "member", V1: "dept:1", V2: path, V3: "PUT"},
		{Ptype: "p", V0: "member", V1: "dept:2", V2: path + "/", V3: "GET"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	profiles := &auditTestProfileService{response: &adminpb.GetAccessContextResponse{
		UserId: 1, Username: "member", Status: 1, DeptId: 1, DepartmentIds: []int64{1, 2}, PolicyRevision: 1,
	}}
	auth := NewAuthority("audit-test-secret", store, profiles, func(context.Context, int64) (*svc.Policy, error) {
		return policy, nil
	})
	for _, tc := range []struct {
		method, url, dept string
		allow             bool
	}{
		{"GET", path, "1", true},
		{"GET", path + "/", "1", true},
		{"PUT", path + "/", "1", true},
		{"GET", path + "/", "2", true},
		{"GET", path, "2", false},
		{"PUT", path + "/", "2", false},
		{"POST", path + "/", "1", false},
		{"GET", path + "//", "1", false},
	} {
		req := httptest.NewRequest(tc.method, tc.url, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Dept-Id", tc.dept)
		allowed := false
		auth.Handle(func(http.ResponseWriter, *http.Request) { allowed = true })(httptest.NewRecorder(), req)
		if allowed != tc.allow {
			t.Errorf("部门 %s %s %s 授权结果为 %v", tc.dept, tc.method, tc.url, allowed)
		}
	}
}

func TestAuthorityResolvedDepartment(t *testing.T) {
	store, token := newAuthorityTestSession(t)
	// 会话签发时主部门为 1，调岗后以身份查询的当前结果为准。
	profiles := &auditTestProfileService{response: &adminpb.GetAccessContextResponse{
		UserId: 1, Username: "admin", Status: 1, DeptId: 2, ResolvedDeptId: new(int64(2)), PolicyRevision: 3,
	}}
	policy, err := svc.NewPolicy(&adminpb.ListPoliciesResponse{Revision: 3})
	if err != nil {
		t.Fatal(err)
	}
	a := NewAuthority("audit-test-secret", store, profiles, func(_ context.Context, revision int64) (*svc.Policy, error) {
		if revision != 3 {
			t.Fatal("应按当前身份的策略版本获取快照")
		}
		return policy, nil
	})
	check := func(header string, wantDept int64) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/sys/menu/my", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Dept-Id", header)
		gotDept := int64(-1)
		before := profiles.calls
		a.Handle(func(w http.ResponseWriter, r *http.Request) {
			gotDept = ActorFromContext(r.Context()).DeptId
		})(httptest.NewRecorder(), req)
		if gotDept != wantDept || profiles.calls != before+1 || !profiles.request.ResolveDepartment || profiles.request.UserId != 1 {
			t.Fatalf("部门头 %q 的身份解析不符，预期 %d，得到 %d，RPC 次数 %d", header, wantDept, gotDept, profiles.calls-before)
		}
	}
	check("", 2)
	if profiles.request.SelectedDeptId != nil {
		t.Fatal("省略部门头时不得发送 JWT 中的旧部门")
	}
	check("2", 2)
	if profiles.request.GetSelectedDeptId() != 2 {
		t.Fatal("未向 RPC 传递显式选择的部门")
	}
	check("1", -1)
	check("invalid", -1)
	profiles.response.DeptId = 0
	profiles.response.ResolvedDeptId = new(int64(0))
	check("0", 0)
	if profiles.request.SelectedDeptId == nil || profiles.request.GetSelectedDeptId() != 0 {
		t.Fatal("显式选择 0 被误当作未传")
	}
	profiles.response.Status = 2
	profiles.response.ResolvedDeptId = nil
	check("invalid", -1)
	if sessions, err := store.List(t.Context(), 1); err != nil || len(sessions) != 0 {
		t.Fatalf("部门头无效时仍应撤销停用账号的会话，剩余 %d，错误 %v", len(sessions), err)
	}
}
