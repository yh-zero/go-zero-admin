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

type GetRoleLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetRoleLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetRoleLogic {
	return &GetRoleLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *GetRoleLogic) GetRole(req *types.GetRoleReq) (resp *types.GetRoleResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	rpcResp, err := l.svcCtx.RoleRpc.GetRole(l.ctx, &adminpb.GetRoleRequest{
		Actor: middleware.ActorFromContext(l.ctx), RoleId: req.Id, IncludeMenuImpact: req.IncludeMenuImpact})
	if err != nil {
		return nil, err
	}
	out := &types.GetRoleResp{Role: mapRoleInfo(rpcResp.Role)}
	if impact := rpcResp.MenuImpact; impact != nil {
		departments := make([]types.RoleImpactDepartment, 0, len(impact.Departments))
		for _, dept := range impact.Departments {
			departments = append(departments, types.RoleImpactDepartment{Id: dept.Id, Name: dept.Name, UserCount: dept.UserCount})
		}
		out.MenuImpact = &types.RoleMenuImpact{BoundUserCount: impact.BoundUserCount, Departments: departments,
			HiddenDepartmentCount: impact.HiddenDepartmentCount, HasGlobalBinding: impact.HasGlobalBinding,
			HasUnassignedBinding: impact.HasUnassignedBinding, Snapshot: impact.Snapshot}
	}
	return out, nil
}
