package svc

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/casbinauth"
	"go-zero-admin/pkg/xerr"
)

type operationUser struct {
	model.SysUserModel
	access   model.AccessContext
	selected *int64
	err      error
}

func (u *operationUser) ResolveAccessContext(_ context.Context, _ int64, selected *int64) (*model.AccessContext, error) {
	u.selected = selected
	return &u.access, u.err
}

func TestRequireOperationQueryErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want uint32
	}{
		{model.ErrNotFound, xerr.PERMISSION_DENIED},
		{context.Canceled, xerr.REQUEST_CANCELED},
		{context.DeadlineExceeded, xerr.REQUEST_TIMEOUT},
		{nil, xerr.DB_ERROR}, // 缺少策略版本
	} {
		s := &ServiceContext{SysUserModel: &operationUser{err: tc.err}}
		err := s.RequireOperation(t.Context(), &adminpb.Actor{UserId: 8, DeptId: 3}, "/v1/sys/dict/12", "PUT")
		if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != tc.want {
			t.Fatalf("身份复核预期业务码 %d，实际 %v", tc.want, err)
		}
	}
}

func TestRequireOperation(t *testing.T) {
	source := &policyTestSource{version: 1, rules: []casbinauth.PolicyRule{
		{Ptype: "p", V0: "user:8", V1: "dept:3", V2: "/v1/sys/dict/:id", V3: "PUT"},
		{Ptype: "p", V0: "user:8", V1: "dept:0", V2: "/v1/sys/dict/:id", V3: "PUT"},
	}}
	u := &operationUser{access: model.AccessContext{Status: 1, Revision: 1, DeptID: 3, ResolvedDeptID: new(int64(3))}}
	h, err := casbinauth.NewHolder(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &ServiceContext{Enforcer: h, CasbinRuleModel: source, SysPolicyStateModel: source, SysUserModel: u}
	check := func(a *adminpb.Actor, method string, allow bool) {
		t.Helper()
		err := s.RequireOperation(t.Context(), a, "/v1/sys/dict/12", method)
		if (err == nil) != allow {
			t.Fatalf("期望允许 %v，错误 %v", allow, err)
		}
	}
	a := &adminpb.Actor{UserId: 8, DeptId: 3}
	check(nil, "PUT", false)
	check(a, "PUT", true)
	if u.selected == nil || *u.selected != 3 {
		t.Fatal("RPC 未按操作部门独立复核")
	}
	check(a, "DELETE", false)
	u.access.ResolvedDeptID = nil
	check(a, "PUT", false)
	u.access.ResolvedDeptID = new(int64(4))
	check(a, "PUT", false)
	unassigned := &adminpb.Actor{UserId: 8}
	check(unassigned, "PUT", false)
	u.access.ResolvedDeptID = new(int64(0))
	check(unassigned, "PUT", true)
	if u.selected != nil {
		t.Fatal("主部门失效且无备选时，部门 0 应按默认规则复核")
	}
	u.access.ResolvedDeptID = new(int64(3))
	u.access.Status = 2
	check(a, "PUT", false)
	u.access.Status = 1
	source.version = 2
	source.rules = []casbinauth.PolicyRule{{Ptype: "p", V0: "user:8", V1: "dept:3", V2: "/v1/sys/dict/12", V3: "PUT"}}
	u.access.Revision = 2
	check(a, "PUT", true)
	u.access.Revision = 1
	check(a, "PUT", false)
	u.access.Revision = 2
	if err := s.RequireOperation(t.Context(), a, "/v1/sys/dict/13", "PUT"); err == nil {
		t.Fatal("单条记录的授权不得扩展到其他字典")
	}
	source.version = 3
	source.rules = nil
	u.access.Revision = 3
	check(a, "PUT", false)
}
