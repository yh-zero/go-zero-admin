package model

import (
	"context"
	"errors"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

const (
	MaxNotificationCleanupBatch = 1000
	expiredNotifications        = `SELECT id FROM sys_notification WHERE status='published' AND deleted_at IS NULL
AND expire_at < NOW() - INTERVAL ? DAY AND publish_at<=NOW() ORDER BY expire_at,id LIMIT ? FOR UPDATE SKIP LOCKED`
	offlineNotifications = `SELECT id FROM sys_notification WHERE status='offline' AND deleted_at IS NULL
AND updated_at < NOW() - INTERVAL ? DAY AND publish_at<=NOW() ORDER BY updated_at,id LIMIT ? FOR UPDATE SKIP LOCKED`
)

// PurgeInactive 仅清理超过保留期的过期、下线通知。已读记录和通知共用每批行数预算。
func (m *notificationModel) PurgeInactive(ctx context.Context, days, batch int) (int64, error) {
	if days < 1 || batch < 1 || batch > MaxNotificationCleanupBatch {
		return 0, errors.New("通知清理参数无效")
	}
	var deleted int64
	err := m.conn.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var err error
		deleted, err = purgeInactiveNotifications(ctx, s, days, batch)
		return err
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

func purgeInactiveNotifications(ctx context.Context, s sqlx.Session, days, batch int) (int64, error) {
	// 分别按过期、下线时间取最早一批，避免 OR 合并后遍历永久通知。多实例跳过已锁定的通知。
	var ids []int64
	for _, query := range []string{expiredNotifications, offlineNotifications} {
		if err := s.QueryRowsCtx(ctx, &ids, query, days, batch-len(ids)); err != nil {
			return 0, err
		}
		if len(ids) == batch {
			break
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}

	args := make([]any, 0, len(ids)+1)
	for _, id := range ids {
		args = append(args, id)
	}
	in := " IN (" + inPlaceholders(len(ids)) + ")" + retentionGuard
	result, err := s.ExecCtx(ctx, "DELETE FROM sys_notification_read WHERE notification_id"+in+
		" ORDER BY notification_id,user_id LIMIT ?", append(args, batch)...)
	if err != nil {
		return 0, err
	}
	reads, err := result.RowsAffected()
	if err != nil || reads == int64(batch) {
		// 全员通知的已读数可能很大，下一批从仍存在的父记录继续。
		return reads, err
	}
	result, err = s.ExecCtx(ctx, "DELETE FROM sys_notification WHERE id"+in+
		" AND NOT EXISTS (SELECT 1 FROM sys_notification_read WHERE notification_id=sys_notification.id) ORDER BY id LIMIT ?",
		append(args, int64(batch)-reads)...)
	if err != nil {
		return 0, err
	}
	notifications, err := result.RowsAffected()
	return reads + notifications, err
}
