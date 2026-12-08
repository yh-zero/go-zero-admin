package roleservicelogic

import (
	"errors"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/casbinauth"
	"go-zero-admin/pkg/xerr"
)

func TestRoleImpactDeniedWithoutGrantPermission(t *testing.T) {
	holder, err := casbinauth.NewHolder(nil)
	if err != nil {
		t.Fatal(err)
	}
	logic := NewGetRoleLogic(t.Context(), &svc.ServiceContext{Enforcer: holder})
	for _, actor := range []*adminpb.Actor{nil, {UserId: 4, DeptId: 2}} {
		result, err := logic.GetRole(&adminpb.GetRoleRequest{Actor: actor, RoleId: 3, IncludeMenuImpact: true})
		var denied *xerr.CodeError
		if result != nil || !errors.As(err, &denied) || denied.GetErrCode() != xerr.PERMISSION_DENIED {
			t.Fatalf("未获授权不能读取影响汇总: %v, %v", result, err)
		}
	}
}
