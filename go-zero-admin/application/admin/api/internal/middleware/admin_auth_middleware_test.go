package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMarkAuditIdentityUsesSelectedDepartment(t *testing.T) {
	ctx := context.WithValue(context.Background(), auditContextKey, &auditState{})
	MarkAuditIdentity(ctx, 1, "admin", 2)
	if got := ctx.Value(auditContextKey).(*auditState).deptId; got != 2 {
		t.Fatalf("审计部门应为实际选择部门: %d", got)
	}
}

func TestSecurityEventsRouteIsOwnAccountRoute(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/sys/auth/security-events", nil)
	if !isOwnAccountRoute(req) {
		t.Fatal("本人安全事件接口应使用会话身份，不依赖菜单权限")
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/sys/auth/security-events", nil)
	if isOwnAccountRoute(req) {
		t.Fatal("非 GET 方法不能放行本人安全事件接口")
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/sys/user/password/change", nil)
	if !isOwnAccountRoute(req) {
		t.Fatal("自助改密应只依赖本人会话，不要求用户管理权限")
	}
}

func TestPersonalMenuRoutesAreOwnAccountRoutes(t *testing.T) {
	for _, path := range []string{"/v1/sys/menu/my", "/v1/sys/menu/my/perm-codes"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if !isOwnAccountRoute(req) {
			t.Fatalf("个人菜单接口应按本人会话处理: %s", path)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/sys/menu/tree", nil)
	if isOwnAccountRoute(req) {
		t.Fatal("完整菜单树仍需要菜单管理权限")
	}
}
