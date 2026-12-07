package notification

import (
	"go-zero-admin/application/admin/api/internal/types"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
)

func mapNotification(row *adminpb.NotificationInfo) *types.NotificationInfo {
	return &types.NotificationInfo{Id: row.Id, Title: row.Title, Content: row.Content, Level: row.Level, Link: row.Link, AudienceType: row.AudienceType, AudienceId: row.AudienceId, PublishAt: row.PublishAt, ExpireAt: row.ExpireAt, Status: row.Status, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, IsRead: row.IsRead}
}
