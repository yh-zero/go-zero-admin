package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SysAuditLogModel = (*customSysAuditLogModel)(nil)

var ErrInvalidAuditFilter = errors.New("invalid audit log filter")
var auditPathEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

type (
	SysAuditLogModel interface {
		sysAuditLogModel
		InsertEvent(ctx context.Context, event *SysAuditLog, occurredAt int64) error
		WalkLoginHistory(ctx context.Context, f AuditLogListFilter, visit func(ip, userAgent string) bool) error
		WalkExportAudit(ctx context.Context, f AuditLogListFilter, visit func(*AuditLogRow) error) error
		ListAuditLogPage(ctx context.Context, f AuditLogListFilter, page, pageSize int64) ([]*AuditLogRow, int64, error)
		PurgeBefore(ctx context.Context, cutoffUnix int64, batchSize int) (int64, error)
	}

	customSysAuditLogModel struct {
		*defaultSysAuditLogModel
	}
)

// AuditLogListFilter 审计列表筛选（空值/0 不过滤）。
type AuditLogListFilter struct {
	Module        string
	Action        string
	UserId        int64
	Username      string
	Method        string
	Path          string
	IP            string
	Result        int64
	StartTime     int64
	EndTime       int64
	MinDurationMs int64
	MaxDurationMs int64
}

type AuditLogRow struct {
	Id         int64         `db:"id"`
	UserId     int64         `db:"user_id"`
	DeptId     sql.NullInt64 `db:"dept_id"`
	Username   string        `db:"username"`
	Module     string        `db:"module"`
	Action     string        `db:"action"`
	Method     string        `db:"method"`
	Path       string        `db:"path"`
	Params     string        `db:"params"`
	Result     int32         `db:"result"`
	ErrorMsg   string        `db:"error_msg"`
	IP         string        `db:"ip"`
	UserAgent  string        `db:"user_agent"`
	DurationMs int32         `db:"duration_ms"`
	CreatedAt  int64         `db:"created_at"`
}

// DepartmentID 区分未记录的历史部门与明确选择的无部门身份。
func (r *AuditLogRow) DepartmentID() *int64 {
	if !r.DeptId.Valid {
		return nil
	}
	return &r.DeptId.Int64
}

// InsertEvent 使用请求结束时间，避免异步排队改变筛选和保留期限。旧 API 缺少时间时沿用数据库时钟。
func (m *customSysAuditLogModel) InsertEvent(ctx context.Context, event *SysAuditLog, occurredAt int64) error {
	const query = `INSERT INTO sys_audit_log
 (user_id,dept_id,username,module,action,method,path,params,result,error_msg,ip,user_agent,duration_ms,created_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,IF(?=0,NOW(),FROM_UNIXTIME(?)))`
	result, err := m.ExecNoCacheCtx(ctx, query, event.UserId, event.DeptId, event.Username, event.Module,
		event.Action, event.Method, event.Path, event.Params, event.Result, event.ErrorMsg, event.Ip,
		event.UserAgent, event.DurationMs, occurredAt, occurredAt)
	if err != nil {
		return err
	}
	// 提交成功后只失效新主键的缓存，缓存故障不能触发审计重复入库。
	id, err := result.LastInsertId()
	if err != nil || m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysAuditLogIdPrefix, id)) != nil {
		logx.WithContext(ctx).Error("审计已写入，新记录缓存失效未确认")
	}
	return nil
}

func NewSysAuditLogModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) SysAuditLogModel {
	return &customSysAuditLogModel{defaultSysAuditLogModel: newSysAuditLogModel(conn, c, opts...)}
}

func auditLogWhere(f AuditLogListFilter) (string, []any, error) {
	if f.StartTime < 0 || f.EndTime < 0 || f.MinDurationMs < 0 || f.MaxDurationMs < 0 ||
		(f.StartTime > 0 && f.EndTime > 0 && f.StartTime > f.EndTime) ||
		(f.MinDurationMs > 0 && f.MaxDurationMs > 0 && f.MinDurationMs > f.MaxDurationMs) {
		return "", nil, ErrInvalidAuditFilter
	}
	where := "1=1"
	var args []any
	if f.Module != "" {
		where += " AND module=?"
		args = append(args, f.Module)
	}
	if f.Action != "" {
		where += " AND action=?"
		args = append(args, f.Action)
	}
	if f.UserId > 0 {
		where += " AND user_id=?"
		args = append(args, f.UserId)
	}
	if f.Username != "" {
		where += " AND username=?"
		args = append(args, f.Username)
	}
	if f.Method != "" {
		where += " AND method=?"
		args = append(args, f.Method)
	}
	if f.Path != "" {
		where += " AND path LIKE ? ESCAPE '!'"
		args = append(args, "%"+auditPathEscaper.Replace(f.Path)+"%")
	}
	if f.IP != "" {
		where += " AND ip=?"
		args = append(args, f.IP)
	}
	if f.Result > 0 {
		where += " AND result=?"
		args = append(args, f.Result)
	}
	if f.StartTime > 0 {
		where += " AND created_at>=FROM_UNIXTIME(?)"
		args = append(args, f.StartTime)
	}
	if f.EndTime > 0 {
		where += " AND created_at<=FROM_UNIXTIME(?)"
		args = append(args, f.EndTime)
	}
	if f.MinDurationMs > 0 {
		where += " AND duration_ms>=?"
		args = append(args, f.MinDurationMs)
	}
	if f.MaxDurationMs > 0 {
		where += " AND duration_ms<=?"
		args = append(args, f.MaxDurationMs)
	}
	return where, args, nil
}

// WalkLoginHistory 沿用户、模块、动作和时间的联合索引分批读取。相同秒内用主键续查，visit 返回 false 即停止。
func (m *customSysAuditLogModel) WalkLoginHistory(ctx context.Context, f AuditLogListFilter, visit func(ip, userAgent string) bool) error {
	if f.UserId <= 0 || f.Module == "" || f.Action == "" || f.EndTime <= 0 {
		return ErrInvalidAuditFilter
	}
	where, args, err := auditLogWhere(f)
	if err != nil {
		return err
	}
	const batch = 256
	const fields = "SELECT id,UNIX_TIMESTAMP(created_at) AS created_unix,ip,user_agent FROM sys_audit_log WHERE "
	const order = " ORDER BY created_at DESC,id DESC LIMIT ?"
	return m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var beforeTime, beforeID int64
		for {
			query, params := fields+where, args
			if beforeID > 0 {
				query += " AND (created_at<FROM_UNIXTIME(?) OR (created_at=FROM_UNIXTIME(?) AND id<?))"
				params = append(params, beforeTime, beforeTime, beforeID)
			}
			var rows []struct {
				Id        int64  `db:"id"`
				CreatedAt int64  `db:"created_unix"`
				IP        string `db:"ip"`
				UserAgent string `db:"user_agent"`
			}
			if err := s.QueryRowsCtx(ctx, &rows, query+order, append(params, batch)...); err != nil {
				return err
			}
			for _, row := range rows {
				if !visit(row.IP, row.UserAgent) {
					return nil
				}
			}
			if len(rows) < batch {
				return ctx.Err()
			}
			last := rows[len(rows)-1]
			beforeTime, beforeID = last.CreatedAt, last.Id
		}
	})
}

func (m *customSysAuditLogModel) ListAuditLogPage(ctx context.Context, f AuditLogListFilter, page, pageSize int64) ([]*AuditLogRow, int64, error) {
	where, args, err := auditLogWhere(f)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := m.QueryRowNoCacheCtx(ctx, &total, "SELECT COUNT(*) FROM sys_audit_log WHERE "+where, args...); err != nil {
		return nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	var rows []*AuditLogRow
	err = m.QueryRowsNoCacheCtx(ctx, &rows,
		"SELECT id, COALESCE(user_id,0) AS user_id, dept_id, username, module, action, method, path, COALESCE(params,'') AS params, "+
			"result, error_msg, ip, user_agent, duration_ms, UNIX_TIMESTAMP(created_at) AS created_at "+
			"FROM sys_audit_log WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?",
		append(args, pageSize, (page-1)*pageSize)...)
	return rows, total, err
}

// PurgeBefore 每批限制删除行数，由调用方控制频率，避免长事务和大批删除。
func (m *customSysAuditLogModel) PurgeBefore(ctx context.Context, cutoffUnix int64, batchSize int) (int64, error) {
	if cutoffUnix <= 0 || batchSize <= 0 {
		return 0, ErrInvalidAuditFilter
	}
	result, err := m.ExecNoCacheCtx(ctx, "DELETE FROM sys_audit_log WHERE created_at<FROM_UNIXTIME(?)"+retentionGuard+" ORDER BY created_at,id LIMIT ?", cutoffUnix, batchSize)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
