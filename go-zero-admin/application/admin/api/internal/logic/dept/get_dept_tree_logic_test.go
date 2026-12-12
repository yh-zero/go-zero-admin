package dept

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"
)

func TestDepartmentLeaderAccessUsesRequestPolicy(t *testing.T) {
	actor := &adminpb.Actor{UserId: 1, DeptId: 2}
	if ok, err := departmentMembersReadable(t.Context(), actor); err == nil || ok {
		t.Fatal("缺少请求策略时不能读取成员")
	}
	policy, err := svc.NewPolicy(&adminpb.ListPoliciesResponse{Revision: 3, Rules: []*adminpb.PolicyRule{
		{Ptype: "p", V0: "user:1", V1: "dept:2", V2: "/v1/sys/user/list", V3: "GET"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), middleware.CtxKeyPolicy, policy)
	if err := checkDepartmentLeaderAccess(ctx, actor, 8); err != nil {
		t.Fatal(err)
	}
	actor.DeptId = 3
	if code, ok := xerr.AsCodeError(checkDepartmentLeaderAccess(ctx, actor, 8)); !ok || code.GetErrCode() != xerr.PERMISSION_DENIED {
		t.Fatal("不能跨部门使用读取成员的权限")
	}
}
