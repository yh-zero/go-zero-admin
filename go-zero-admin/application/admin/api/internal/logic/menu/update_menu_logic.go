package menu

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateMenuLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateMenuLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateMenuLogic {
	return &UpdateMenuLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *UpdateMenuLogic) UpdateMenu(req *types.UpdateMenuReq) (*types.EmptyResp, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	var expected *adminpb.MenuExpectedValues
	if v := req.ExpectedValues; v != nil {
		expected = &adminpb.MenuExpectedValues{
			ParentId: v.ParentId, Title: v.Title, Name: v.Name, Type: v.Type, Path: v.Path,
			Component: v.Component, PermCode: v.PermCode, Icon: v.Icon, Sort: v.Sort, Visible: v.Visible,
			Status: v.Status, ApiIds: v.ApiIds, CheckApiIds: v.ApiIds != nil,
		}
	}
	_, err := l.svcCtx.MenuRpc.UpdateMenu(l.ctx, &adminpb.UpdateMenuRequest{
		ExpectedValues: expected,
		Actor:          middleware.ActorFromContext(l.ctx), MenuId: req.Id, ParentId: req.ParentId, Title: req.Title, Name: req.Name,
		Type: req.Type, Path: req.Path, Component: req.Component, PermCode: req.PermCode,
		Icon: req.Icon, Sort: req.Sort, Visible: req.Visible, Status: req.Status,
		ApiIds: req.ApiIds, UpdateApiIds: req.ApiIds != nil,
	})
	return &types.EmptyResp{}, err
}
