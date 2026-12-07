package notificationservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type ReadNotificationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewReadNotificationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReadNotificationLogic {
	return &ReadNotificationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ReadNotificationLogic) ReadNotification(in *adminpb.ReadNotificationRequest) (*adminpb.NoDataResponse, error) {
	if err := l.svcCtx.NotificationModel.MarkRead(l.ctx, in.Actor, in.Id, in.All); err != nil {
		return nil, notificationError(err)
	}
	return &adminpb.NoDataResponse{}, nil
}
