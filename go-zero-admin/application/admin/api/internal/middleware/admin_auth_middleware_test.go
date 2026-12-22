package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
)

func TestAccessDepartment(t *testing.T) {
	zero, one, two := int64(0), int64(1), int64(2)
	for _, tc := range []struct {
		name     string
		header   string
		home     int64
		resolved *int64
		allowed  []int64
		want     int64
	}{
		{"旧版主部门优先", "", 1, nil, []int64{2, 1}, 1},
		{"旧版主部门失效", "", 1, nil, []int64{2, 3}, 2},
		{"旧版无备选", "", 1, nil, nil, 0},
		{"旧版未分配", "", 0, nil, []int64{2}, 0},
		{"旧版越界", "2", 1, nil, []int64{1}, -1},
		{"旧版显式零", "0", 0, nil, []int64{2}, 0},
		{"旧版禁止清空", "0", 1, nil, nil, -1},
		{"已验证部门", "2", 1, &two, nil, 2},
		{"禁止替换选择", "2", 1, &one, []int64{2}, -1},
		{"失效后回退", "", 1, &zero, nil, 0},
		{"禁止显式清空", "0", 1, &zero, nil, -1},
		{"负数", "-1", 1, &one, nil, -1},
		{"溢出", "9223372036854775808", 1, &one, nil, -1},
		{"格式错误", "x", 1, &one, nil, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, valid := selectedDepartment(tc.header)
			got, allowed := accessDepartment(&adminpb.GetAccessContextResponse{
				DeptId: tc.home, DepartmentIds: tc.allowed, ResolvedDeptId: tc.resolved,
			}, selected)
			if (valid && allowed) != (tc.want >= 0) || (tc.want >= 0 && got != tc.want) {
				t.Fatalf("期望部门 %d，实际 %d，允许 %v", tc.want, got, valid && allowed)
			}
		})
	}
}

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
