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

type CreateNotificationLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewCreateNotificationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateNotificationLogic {
	return &CreateNotificationLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CreateNotificationLogic) CreateNotification(req *types.CreateNotificationReq) (resp *types.NotificationInfo, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	result, err := l.svcCtx.NotificationRpc.CreateNotification(l.ctx, &adminpb.CreateNotificationRequest{Actor: middleware.ActorFromContext(l.ctx), Title: req.Title, Content: req.Content, Level: req.Level, Link: req.Link, AudienceType: req.AudienceType, AudienceId: req.AudienceId, PublishAt: req.PublishAt, ExpireAt: req.ExpireAt})
	if err != nil {
		return nil, err
	}
	return mapNotification(result), nil
}
