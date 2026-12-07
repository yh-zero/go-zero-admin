package notificationservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListNotificationsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListNotificationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListNotificationsLogic {
	return &ListNotificationsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListNotificationsLogic) ListNotifications(in *adminpb.ListNotificationsRequest) (*adminpb.ListNotificationsResponse, error) {
	rows, total, err := l.svcCtx.NotificationModel.ListAdmin(l.ctx, in.Status, in.Page.GetPage(), in.Page.GetPageSize())
	if err != nil {
		return nil, notificationError(err)
	}
	resp := &adminpb.ListNotificationsResponse{List: make([]*adminpb.NotificationInfo, 0, len(rows)), Page: &adminpb.PageResponse{Total: total}}
	for _, row := range rows {
		resp.List = append(resp.List, mapNotification(row))
	}
	return resp, nil
}
