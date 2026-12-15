package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
)

type NotificationRow struct {
	Id           int64  `db:"id"`
	Title        string `db:"title"`
	Content      string `db:"content"`
	Level        string `db:"level"`
	Link         string `db:"link"`
	AudienceType string `db:"audience_type"`
	AudienceId   int64  `db:"audience_id"`
	PublishAt    int64  `db:"publish_at"`
	ExpireAt     int64  `db:"expire_at"`
	Status       string `db:"status"`
	CreatedAt    int64  `db:"created_at"`
	UpdatedAt    int64  `db:"updated_at"`
	IsRead       bool   `db:"is_read"`
}

type MyNotificationFilter struct {
	Page, PageSize              int64
	UnreadOnly, UnreadCountOnly bool
}

type NotificationModel interface {
	Create(context.Context, *adminpb.Actor, *NotificationRow) (int64, error)
	ListForUser(context.Context, *adminpb.Actor, MyNotificationFilter) ([]*NotificationRow, int64, int64, error)
	MarkRead(context.Context, *adminpb.Actor, int64, bool) error
	ListAdmin(context.Context, string, int64, int64) ([]*NotificationRow, int64, error)
	Offline(context.Context, int64) error
	FindOne(context.Context, int64) (*NotificationRow, error)
	PurgeInactive(ctx context.Context, days, batch int) (int64, error)
}

type notificationModel struct{ conn sqlx.SqlConn }

func NewNotificationModel(conn sqlx.SqlConn) NotificationModel { return &notificationModel{conn: conn} }

func validNotificationLevel(level string) bool {
	return level == "info" || level == "success" || level == "warning" || level == "error"
}

func (m *notificationModel) Create(ctx context.Context, actor *adminpb.Actor, row *NotificationRow) (int64, error) {
	if row.Title == "" || row.Content == "" || len(row.Title) > 128 || len(row.Content) > 2000 || len(row.Link) > 255 || !validNotificationLevel(row.Level) {
		return 0, fmt.Errorf("通知参数无效")
	}
	if row.Link != "" && !strings.HasPrefix(row.Link, "/") {
		return 0, fmt.Errorf("通知链接必须是站内路径")
	}
	if row.AudienceType != "ALL" && row.AudienceType != "USER" && row.AudienceType != "DEPT" && row.AudienceType != "ROLE" {
		return 0, fmt.Errorf("通知受众类型无效")
	}
	if row.AudienceType == "ALL" {
		row.AudienceId = 0
	} else if row.AudienceId <= 0 {
		return 0, fmt.Errorf("定向通知必须指定受众")
	}
	if row.PublishAt <= 0 {
		row.PublishAt = time.Now().Unix()
	}
	if row.ExpireAt > 0 && row.ExpireAt <= row.PublishAt {
		return 0, fmt.Errorf("过期时间必须晚于发布时间")
	}
	if row.AudienceType != "ALL" {
		var count int64
		var table, field string
		switch row.AudienceType {
		case "USER":
			table, field = "sys_user", "id"
		case "DEPT":
			table, field = "sys_dept", "id"
		case "ROLE":
			table, field = "sys_role", "id"
		}
		if err := m.conn.QueryRowCtx(ctx, &count, "SELECT COUNT(*) FROM "+table+" WHERE "+field+"=? AND status=1 AND deleted_at IS NULL", row.AudienceId); err != nil {
			return 0, err
		}
		if count != 1 {
			return 0, fmt.Errorf("通知受众不存在或已停用")
		}
	}
	var creator any
	if actor != nil && actor.UserId > 0 {
		creator = actor.UserId
	}
	var expire any
	if row.ExpireAt > 0 {
		expire = time.Unix(row.ExpireAt, 0)
	}
	result, err := m.conn.ExecCtx(ctx, "INSERT INTO sys_notification (title,content,level,link,audience_type,audience_id,publish_at,expire_at,status,created_by) VALUES (?,?,?,?,?,?,?,?,?,?)", row.Title, row.Content, row.Level, row.Link, row.AudienceType, row.AudienceId, time.Unix(row.PublishAt, 0), expire, "published", creator)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

const notificationSelect = "SELECT n.id,n.title,n.content,n.level,n.link,n.audience_type,n.audience_id,UNIX_TIMESTAMP(n.publish_at) AS publish_at,COALESCE(UNIX_TIMESTAMP(n.expire_at),0) AS expire_at,n.status,UNIX_TIMESTAMP(n.created_at) AS created_at,UNIX_TIMESTAMP(n.updated_at) AS updated_at,"

const (
	activeNotification = `n.status='published' AND n.publish_at<=NOW()
AND (n.expire_at IS NULL OR n.expire_at>NOW()) AND n.deleted_at IS NULL`
	directAudience = `(n.audience_type='ALL' OR (n.audience_type='USER' AND n.audience_id=?)
OR (n.audience_type='DEPT' AND n.audience_id=?))`
	roleAudience = `(n.audience_type='ROLE' AND n.audience_id IN (
SELECT r.id FROM casbin_rule g JOIN sys_role r ON r.code=g.v1
WHERE r.status=1 AND r.deleted_at IS NULL AND g.ptype='g' AND g.v0=? AND g.v2 IN (?,'*')))`
)

// 先按总数判断页码，再计算偏移量，防止大页码乘法溢出后错误返回首页。
func notificationOffset(page, pageSize, total int64) (int64, bool) {
	if total == 0 || page-1 > (total-1)/pageSize {
		return 0, false
	}
	return (page - 1) * pageSize, true
}

func (m *notificationModel) ListForUser(ctx context.Context, actor *adminpb.Actor, filter MyNotificationFilter) ([]*NotificationRow, int64, int64, error) {
	if actor == nil || actor.UserId <= 0 {
		return nil, 0, 0, fmt.Errorf("缺少操作者")
	}
	from := ` FROM sys_notification n LEFT JOIN sys_notification_read nr
ON nr.notification_id=n.id AND nr.user_id=? WHERE ` + activeNotification
	if filter.UnreadOnly || filter.UnreadCountOnly {
		from += " AND nr.user_id IS NULL"
	}
	// 两类受众互斥。分开走受众索引，避免对每条角色通知重复查授权。
	direct := from + " AND " + directAudience
	roles := from + " AND " + roleAudience
	user, dept := fmt.Sprintf("user:%d", actor.UserId), fmt.Sprintf("dept:%d", actor.DeptId)
	const aggregate = "SELECT COUNT(*) AS total,COUNT(nr.notification_id) AS seen"
	countQuery := "SELECT SUM(total) AS total,SUM(total-seen) AS unread FROM (" +
		aggregate + direct + " UNION ALL " + aggregate + roles + ") AS counts"
	var counts struct {
		Total  int64 `db:"total"`
		Unread int64 `db:"unread"`
	}
	if err := m.conn.QueryRowCtx(ctx, &counts, countQuery, actor.UserId, actor.UserId, actor.DeptId, actor.UserId, user, dept); err != nil {
		return nil, 0, 0, err
	}
	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	rows := make([]*NotificationRow, 0)
	offset, ok := notificationOffset(page, pageSize, counts.Total)
	if filter.UnreadCountOnly || !ok {
		return rows, counts.Total, counts.Unread, nil
	}
	// 各分支只取截至本页的 ID 和已读状态，合并分页后再读取正文。
	const ids = "SELECT n.id,nr.user_id IS NOT NULL AS is_read"
	const latest = " ORDER BY n.id DESC LIMIT ?"
	limit := offset + min(pageSize, counts.Total-offset)
	query := notificationSelect + "p.is_read FROM sys_notification n JOIN ((" +
		ids + direct + latest + ") UNION ALL (" + ids + roles + latest +
		") ORDER BY id DESC LIMIT ? OFFSET ?) p ON n.id=p.id ORDER BY n.id DESC"
	err := m.conn.QueryRowsCtx(ctx, &rows, query, actor.UserId, actor.UserId, actor.DeptId, limit,
		actor.UserId, user, dept, limit, pageSize, offset)
	return rows, counts.Total, counts.Unread, err
}

func (m *notificationModel) MarkRead(ctx context.Context, actor *adminpb.Actor, id int64, all bool) error {
	if actor == nil || actor.UserId <= 0 {
		return fmt.Errorf("缺少操作者")
	}
	if !all && id <= 0 {
		return fmt.Errorf("必须指定通知或全部已读")
	}
	// 与清理持有的排他锁互斥，即使在读已提交隔离级别也不能为已删除的通知写入已读记录。
	const insert = "INSERT IGNORE INTO sys_notification_read (notification_id,user_id) "
	const visible = "SELECT n.id,? FROM sys_notification n WHERE " + activeNotification + " AND "
	const lock = " FOR SHARE OF n"
	user, dept := fmt.Sprintf("user:%d", actor.UserId), fmt.Sprintf("dept:%d", actor.DeptId)
	if all {
		// 两个互斥分支分别按受众查找并加锁，避免扫描其他角色的通知。
		const query = insert + "(" + visible + directAudience + lock + ") UNION ALL (" + visible + roleAudience + lock + ")"
		_, err := m.conn.ExecCtx(ctx, query, actor.UserId, actor.UserId, actor.DeptId, actor.UserId, user, dept)
		return err
	}
	const query = insert + visible + "n.id=? AND (" + directAudience + " OR " + roleAudience + ")" + lock
	result, err := m.conn.ExecCtx(ctx, query, actor.UserId, id, actor.UserId, actor.DeptId, user, dept)
	if err != nil {
		return err
	}
	_, err = result.RowsAffected()
	return err
}

func (m *notificationModel) ListAdmin(ctx context.Context, status string, page, pageSize int64) ([]*NotificationRow, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	where := "n.deleted_at IS NULL"
	var args []any
	if status != "" {
		where += " AND n.status=?"
		args = append(args, status)
	}
	var total int64
	if err := m.conn.QueryRowCtx(ctx, &total, "SELECT COUNT(*) FROM sys_notification n WHERE "+where, args...); err != nil {
		return nil, 0, err
	}
	rows := make([]*NotificationRow, 0)
	offset, ok := notificationOffset(page, pageSize, total)
	if !ok {
		return rows, total, nil
	}
	query := notificationSelect + "0 AS is_read FROM sys_notification n WHERE " + where + " ORDER BY n.id DESC LIMIT ? OFFSET ?"
	args = append(args, pageSize, offset)
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	return rows, total, err
}

func (m *notificationModel) Offline(ctx context.Context, id int64) error {
	result, err := m.conn.ExecCtx(ctx, "UPDATE sys_notification SET status='offline' WHERE id=? AND deleted_at IS NULL", id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return sqlx.ErrNotFound
	}
	return nil
}

func (m *notificationModel) FindOne(ctx context.Context, id int64) (*NotificationRow, error) {
	row := new(NotificationRow)
	err := m.conn.QueryRowCtx(ctx, row, notificationSelect+"0 AS is_read FROM sys_notification n WHERE n.id=? AND n.deleted_at IS NULL", id)
	return row, err
}
