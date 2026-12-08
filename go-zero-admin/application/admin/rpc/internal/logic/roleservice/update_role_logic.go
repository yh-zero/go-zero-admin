package roleservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type UpdateRoleLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateRoleLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateRoleLogic {
	return &UpdateRoleLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *UpdateRoleLogic) UpdateRole(in *adminpb.UpdateRoleRequest) (*adminpb.NoDataResponse, error) {
	if err := requireRoleMutationAllowed(l.ctx, l.svcCtx, in.GetActor(), roleMutationInput{RoleID: uint64(in.RoleId), Code: optionalString(in.Code), MenuIDs: in.MenuIds}); err != nil {
		return nil, err
	}
	if in.UpdateMenus && in.ExpectedMenus == nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	expected := in.GetExpectedScopeValues()
	err := l.svcCtx.SysRoleModel.UpdatePartial(l.ctx, uint64(in.RoleId), model.RolePatch{
		ExpectedScopes: model.RoleScopeValues{DataScope: expected.GetDataScope(), ReadDataScope: expected.GetReadDataScope(),
			WriteDataScope: expected.GetWriteDataScope(), ExportDataScope: expected.GetExportDataScope()},
		Actor: model.UserActor{UserId: in.GetActor().GetUserId(), DeptId: in.GetActor().GetDeptId()},
		Name:  in.Name, Code: in.Code, Description: in.Description, DataScope: in.DataScope,
		ReadDataScope: in.ReadDataScope, WriteDataScope: in.WriteDataScope, ExportDataScope: in.ExportDataScope,
		Sort: in.Sort, Status: in.Status, MenuIds: in.MenuIds, UpdateMenus: in.UpdateMenus,
		ExpectedMenuIds: in.GetExpectedMenus().GetMenuIds(),
	})
	if model.MutationCommitted(err) {
		l.svcCtx.PublishPolicyChanged(l.ctx)
	}
	if err != nil {
		return nil, roleMutationError(err)
	}
	// 状态变更会影响有效策略，保存后广播刷新。
	return &adminpb.NoDataResponse{}, nil
}
