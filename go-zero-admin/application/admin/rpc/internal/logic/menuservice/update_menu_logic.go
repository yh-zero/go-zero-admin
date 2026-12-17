package menuservicelogic

import (
	"context"
	"errors"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type UpdateMenuLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateMenuLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMenuLogic {
	return &UpdateMenuLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *UpdateMenuLogic) UpdateMenu(in *adminpb.UpdateMenuRequest) (*adminpb.NoDataResponse, error) {
	if err := l.svcCtx.RequireOperation(l.ctx, in.GetActor(), fmt.Sprintf("/v1/sys/menu/%d", in.GetMenuId()), "PUT"); err != nil {
		return nil, err
	}
	apiIDs := in.ApiIds
	if in.UpdateApiIds && apiIDs == nil {
		apiIDs = []int64{}
	}
	var expected *model.MenuPatch
	if v := in.ExpectedValues; v != nil {
		expected = &model.MenuPatch{
			ParentId: v.ParentId, Title: v.Title, Name: v.Name, Type: v.Type, Path: v.Path,
			Component: v.Component, PermCode: v.PermCode, Icon: v.Icon, Sort: v.Sort, Visible: v.Visible,
			Status: v.Status, ApiIds: v.ApiIds,
		}
		if v.CheckApiIds && v.ApiIds == nil {
			expected.ApiIds = []int64{}
		}
	}
	err := l.svcCtx.SysMenuModel.UpdatePartial(l.ctx, uint64(in.MenuId), model.MenuPatch{
		Expected: expected,
		ParentId: in.ParentId, Title: in.Title, Name: in.Name, Type: in.Type, Path: in.Path, Component: in.Component, PermCode: in.PermCode, Icon: in.Icon, Sort: in.Sort, Visible: in.Visible, Status: in.Status,
		ApiIds: apiIDs, Actor: model.UserActor{UserId: in.GetActor().GetUserId(), DeptId: in.GetActor().GetDeptId()},
	})
	if model.MutationCommitted(err) {
		l.svcCtx.PublishPolicyChanged(l.ctx)
	}
	if err != nil {
		return nil, menuMutationError(err)
	}
	return &adminpb.NoDataResponse{}, nil
}

func menuMutationError(err error) error {
	if errors.Is(err, model.ErrEditConflict) {
		return xerr.NewErrCodeMsg(409, "菜单已变更，请重新读取后确认")
	}
	if errors.Is(err, model.ErrDataScopeDenied) || errors.Is(err, model.ErrRoleMenuAssignmentDenied) {
		return xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	if errors.Is(err, sqlx.ErrNotFound) {
		return xerr.NewErrCode(xerr.MENU_NOT_FOUND)
	}
	if errors.Is(err, model.ErrInvalidMutation) {
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, err.Error())
	}
	return xerr.NewErrCode(xerr.DB_ERROR)
}
