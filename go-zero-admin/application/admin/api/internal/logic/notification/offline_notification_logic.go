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

type OfflineNotificationLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewOfflineNotificationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *OfflineNotificationLogic {
	return &OfflineNotificationLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *OfflineNotificationLogic) OfflineNotification(req *types.OfflineNotificationReq) (resp *types.EmptyResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	_, err = l.svcCtx.NotificationRpc.OfflineNotification(l.ctx, &adminpb.OfflineNotificationRequest{Actor: middleware.ActorFromContext(l.ctx), Id: req.Id})
	if err != nil {
		return nil, err
	}
	return &types.EmptyResp{}, nil
}
