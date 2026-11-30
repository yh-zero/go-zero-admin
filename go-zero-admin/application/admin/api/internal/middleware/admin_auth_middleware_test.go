package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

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
