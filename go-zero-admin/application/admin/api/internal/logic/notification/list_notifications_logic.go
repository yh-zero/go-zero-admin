// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package notification

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListNotificationsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListNotificationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListNotificationsLogic {
	return &ListNotificationsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListNotificationsLogic) ListNotifications(req *types.ListNotificationsReq) (resp *types.ListNotificationsResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	result, err := l.svcCtx.NotificationRpc.ListNotifications(l.ctx, &adminpb.ListNotificationsRequest{Actor: middleware.ActorFromContext(l.ctx), Page: &adminpb.PageRequest{Page: req.Page, PageSize: req.PageSize}, Status: req.Status})
	if err != nil {
		return nil, err
	}
	resp = &types.ListNotificationsResp{List: make([]*types.NotificationInfo, 0, len(result.List)), Total: result.Page.Total}
	for _, row := range result.List {
		resp.List = append(resp.List, mapNotification(row))
	}
	return resp, nil
}
