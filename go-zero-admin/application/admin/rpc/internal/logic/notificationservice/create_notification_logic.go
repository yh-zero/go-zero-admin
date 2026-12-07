package notificationservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateNotificationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateNotificationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateNotificationLogic {
	return &CreateNotificationLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *CreateNotificationLogic) CreateNotification(in *adminpb.CreateNotificationRequest) (*adminpb.NotificationInfo, error) {
	level := in.Level
	if level == "" {
		level = "info"
	}
	row := &model.NotificationRow{Title: in.Title, Content: in.Content, Level: level, Link: in.Link, AudienceType: in.AudienceType, AudienceId: in.AudienceId, PublishAt: in.PublishAt, ExpireAt: in.ExpireAt, Status: "published"}
	id, err := l.svcCtx.NotificationModel.Create(l.ctx, in.Actor, row)
	if err != nil {
		return nil, notificationError(err)
	}
	row, err = l.svcCtx.NotificationModel.FindOne(l.ctx, id)
	if err != nil {
		return nil, notificationError(err)
	}
	return mapNotification(row), nil
}
