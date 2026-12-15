package notificationservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListMyNotificationsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListMyNotificationsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMyNotificationsLogic {
	return &ListMyNotificationsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListMyNotificationsLogic) ListMyNotifications(in *adminpb.ListMyNotificationsRequest) (*adminpb.ListMyNotificationsResponse, error) {
	rows, total, unread, err := l.svcCtx.NotificationModel.ListForUser(l.ctx, in.GetActor(), model.MyNotificationFilter{
		Page: in.GetPage().GetPage(), PageSize: in.GetPage().GetPageSize(),
		UnreadOnly: in.GetUnreadOnly(), UnreadCountOnly: in.GetUnreadCountOnly(),
	})
	if err != nil {
		return nil, notificationError(err)
	}
	resp := &adminpb.ListMyNotificationsResponse{List: make([]*adminpb.NotificationInfo, 0, len(rows)), Page: &adminpb.PageResponse{Total: total}, UnreadCount: unread}
	for _, row := range rows {
		resp.List = append(resp.List, mapNotification(row))
	}
	return resp, nil
}
