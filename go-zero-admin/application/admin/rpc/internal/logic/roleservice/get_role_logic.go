package roleservicelogic

import (
	"cmp"
	"context"
	"fmt"
	"net/http"

	"github.com/zeromicro/go-zero/core/logx"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type GetRoleLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetRoleLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetRoleLogic {
	return &GetRoleLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *GetRoleLogic) GetRole(in *adminpb.GetRoleRequest) (*adminpb.GetRoleResponse, error) {
	var viewer model.RoleImpactViewer
	if in.IncludeMenuImpact {
		var err error
		viewer, err = menuImpactViewer(l.svcCtx, in.Actor, in.RoleId)
		if err != nil {
			return nil, err
		}
		if err := requireRoleMutationAllowed(l.ctx, l.svcCtx, in.GetActor(), roleMutationInput{RoleID: uint64(in.RoleId)}); err != nil {
			return nil, err
		}
	} else if err := requireRoleActor(l.ctx, l.svcCtx, in.GetActor()); err != nil {
		return nil, err
	}
	role, err := l.svcCtx.SysRoleModel.FindOne(l.ctx, uint64(in.RoleId))
	if err != nil {
		return nil, xerr.NewErrCode(xerr.ROLE_NOT_FOUND)
	}
	if role.DeletedAt.Valid {
		return nil, xerr.NewErrCode(xerr.ROLE_NOT_FOUND)
	}
	info := &adminpb.RoleInfo{
		Id: int64(role.Id), Name: role.Name, Code: role.Code,
		Description: role.Description, DataScope: role.DataScope,
		// 旧角色缓存没有动作范围字段，数据库迁移为这些记录设置了 INHERIT。
		ReadDataScope: cmp.Or(role.ReadDataScope, "INHERIT"), WriteDataScope: cmp.Or(role.WriteDataScope, "INHERIT"),
		ExportDataScope: cmp.Or(role.ExportDataScope, "INHERIT"),
		Sort:            int32(role.Sort), Status: int32(role.Status),
		CreatedAt: role.CreatedAt.Unix(), UpdatedAt: role.UpdatedAt.Unix(),
	}
	// 菜单授权（无效行随菜单软删自动隐藏）
	menuIds, err := l.svcCtx.SysRoleModel.ListMenuIdsByRole(l.ctx, int64(role.Id))
	if err != nil {
		l.Errorf("query role menus error: %v", err)
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	info.MenuIds = menuIds
	if in.IncludeMenuImpact {
		impact, err := l.svcCtx.SysRoleModel.MenuImpact(l.ctx, role.Code, viewer)
		if err != nil {
			return nil, roleMutationError(err)
		}
		info.UserCount = impact.BoundUserCount
		return &adminpb.GetRoleResponse{Role: info, MenuImpact: impact}, nil
	}
	// 用户统计与列表口径一致（casbin g 规则按 user: 前缀计数）
	userCounts, err := l.svcCtx.SysRoleModel.CountUsersByRoleCodes(l.ctx, []string{role.Code})
	if err != nil {
		l.Errorf("count role users error: %v", err)
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	info.UserCount = userCounts[role.Code]
	return &adminpb.GetRoleResponse{Role: info}, nil
}

func menuImpactViewer(s *svc.ServiceContext, actor *adminpb.Actor, roleID int64) (model.RoleImpactViewer, error) {
	viewer := model.RoleImpactViewer{UserID: actor.GetUserId(), DeptID: actor.GetDeptId(), Key: s.Config.JwtAuth.AccessSecret}
	if actor.GetUserId() <= 0 || roleID <= 0 {
		return viewer, xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	allowed, err := s.Enforcer.Enforce(fmt.Sprintf("user:%d", viewer.UserID), fmt.Sprintf("dept:%d", viewer.DeptID),
		model.RoleMenuOperationPath(uint64(roleID)), http.MethodPost)
	if err != nil {
		return viewer, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	if !allowed {
		return viewer, xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	return viewer, nil
}
