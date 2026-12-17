package svc

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/casbinauth"
)

type operationUser struct {
	model.SysUserModel
	access model.AccessContext
}

func (u *operationUser) ReadAccessContext(context.Context, int64) (*model.AccessContext, error) {
	return &u.access, nil
}
func TestRequireOperation(t *testing.T) {
	source := &policyTestSource{version: 1, rules: []casbinauth.PolicyRule{{Ptype: "p", V0: "user:8", V1: "dept:3", V2: "/v1/sys/dict/:id", V3: "PUT"}}}
	u := &operationUser{access: model.AccessContext{Status: 1, Revision: 1, Allowed: []int64{3}}}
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
	check(a, "DELETE", false)
	u.access.Allowed = []int64{4}
	check(a, "PUT", false)
	u.access.Allowed = []int64{3}
	u.access.Status = 2
	check(a, "PUT", false)
	u.access.Status = 1
	source.version = 2
	source.rules = []casbinauth.PolicyRule{{Ptype: "p", V0: "user:8", V1: "dept:3", V2: "/v1/sys/dict/12", V3: "PUT"}}
	u.access.Revision = 2
	check(a, "PUT", true)
	if err := s.RequireOperation(t.Context(), a, "/v1/sys/dict/13", "PUT"); err == nil {
		t.Fatal("单条记录的授权不得扩展到其他字典")
	}
	source.version = 3
	source.rules = nil
	u.access.Revision = 3
	check(a, "PUT", false)
}
