package role

import (
	"context"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/pkg/xerr"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateRoleLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateRoleLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateRoleLogic {
	return &UpdateRoleLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *UpdateRoleLogic) UpdateRole(req *types.UpdateRoleReq) (*types.EmptyResp, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil || req.MenuIds != nil && req.ExpectedMenuIds == nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	var expected *adminpb.RoleScopeValues
	if original := req.ExpectedScopeValues; original != nil {
		expected = &adminpb.RoleScopeValues{DataScope: original.DataScope, ReadDataScope: original.ReadDataScope,
			WriteDataScope: original.WriteDataScope, ExportDataScope: original.ExportDataScope}
	}
	_, err := l.svcCtx.RoleRpc.UpdateRole(l.ctx, &adminpb.UpdateRoleRequest{
		Actor:  middleware.ActorFromContext(l.ctx),
		RoleId: req.Id, Name: req.Name, Code: req.Code, Description: req.Description,
		DataScope: req.DataScope, Sort: req.Sort, Status: req.Status, MenuIds: req.MenuIds, UpdateMenus: req.MenuIds != nil,
		ReadDataScope: req.ReadDataScope, WriteDataScope: req.WriteDataScope, ExportDataScope: req.ExportDataScope,
		ExpectedMenus: menuSnapshot(req.ExpectedMenuIds), ExpectedScopeValues: expected,
	})
	return &types.EmptyResp{}, err
}
