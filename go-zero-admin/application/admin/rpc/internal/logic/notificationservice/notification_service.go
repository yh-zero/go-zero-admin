package notificationservicelogic

import (
	"errors"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
)

func mapNotification(row *model.NotificationRow) *adminpb.NotificationInfo {
	return &adminpb.NotificationInfo{Id: row.Id, Title: row.Title, Content: row.Content, Level: row.Level, Link: row.Link, AudienceType: row.AudienceType, AudienceId: row.AudienceId, PublishAt: row.PublishAt, ExpireAt: row.ExpireAt, Status: row.Status, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, IsRead: row.IsRead}
}

func notificationError(err error) error {
	if errors.Is(err, sqlx.ErrNotFound) {
		return xerr.NewErrCode(xerr.NOT_FOUND)
	}
	if strings.Contains(err.Error(), "无效") || strings.Contains(err.Error(), "必须") || strings.Contains(err.Error(), "不存在") || strings.Contains(err.Error(), "缺少") {
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, err.Error())
	}
	return xerr.NewErrCode(xerr.DB_ERROR)
}
