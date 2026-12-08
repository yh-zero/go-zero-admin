package roleservicelogic

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/protobuf/proto"
)

type scopeEditorActor struct{ roleDetailViewer }

func (scopeEditorActor) IsSuperAdmin(context.Context, int64) (bool, error) { return true, nil }

type scopePatchRecorder struct {
	model.SysRoleModel
	patch model.RolePatch
	id    uint64
}

func (r *scopePatchRecorder) UpdatePartial(_ context.Context, id uint64, patch model.RolePatch) error {
	r.id, r.patch = id, patch
	return model.ErrRoleScopeConflict
}

func TestUpdateRoleRPCMapsScopePreconditionsAndConflict(t *testing.T) {
	recorder := &scopePatchRecorder{}
	logic := NewUpdateRoleLogic(t.Context(), &svc.ServiceContext{SysUserModel: scopeEditorActor{}, SysRoleModel: recorder})
	input := &adminpb.UpdateRoleRequest{RoleId: 19, Actor: &adminpb.Actor{UserId: 7, DeptId: 3},
		DataScope: proto.String("SELF"), ReadDataScope: proto.String("INHERIT"), WriteDataScope: proto.String("DEPT"), ExportDataScope: proto.String("ALL"),
		ExpectedScopeValues: &adminpb.RoleScopeValues{DataScope: "ALL", ReadDataScope: "DEPT_AND_CHILDREN", WriteDataScope: "SELF", ExportDataScope: "DEPT"},
	}
	_, err := logic.UpdateRole(input)
	if code, ok := xerr.AsCodeError(err); !ok || code.GetErrCode() != 409 {
		t.Fatalf("模型范围冲突未转为 409: %v", err)
	}
	p := recorder.patch
	expected := model.RoleScopeValues{DataScope: "ALL", ReadDataScope: "DEPT_AND_CHILDREN", WriteDataScope: "SELF", ExportDataScope: "DEPT"}
	if recorder.id != 19 || p.Actor.UserId != 7 || p.Actor.DeptId != 3 ||
		p.DataScope == nil || *p.DataScope != "SELF" || p.ExportDataScope == nil || *p.ExportDataScope != "ALL" ||
		p.ReadDataScope == nil || *p.ReadDataScope != "INHERIT" || p.WriteDataScope == nil || *p.WriteDataScope != "DEPT" || p.ExpectedScopes != expected {
		t.Fatalf("角色范围更新或对应原值在 RPC 转换时丢失: %+v", p)
	}
}
