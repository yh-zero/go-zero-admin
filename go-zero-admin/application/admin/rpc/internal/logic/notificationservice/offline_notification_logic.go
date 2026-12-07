package notificationservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type OfflineNotificationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewOfflineNotificationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *OfflineNotificationLogic {
	return &OfflineNotificationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *OfflineNotificationLogic) OfflineNotification(in *adminpb.OfflineNotificationRequest) (*adminpb.NoDataResponse, error) {
	if err := l.svcCtx.NotificationModel.Offline(l.ctx, in.Id); err != nil {
		return nil, notificationError(err)
	}
	return &adminpb.NoDataResponse{}, nil
}
