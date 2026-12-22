package model

import (
	"context"
	"database/sql"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type CallFilter struct {
	DeptId, AppId, Days, Offset, Limit int64
	Keyword, Status, RequestId         string
	AllDepartments                     bool
}
type CallRow struct {
	Id        int64         `db:"id"`
	ThreadId  int64         `db:"thread_id"`
	RequestId string        `db:"request_id"`
	Username  string        `db:"username"`
	DeptName  string        `db:"dept_name"`
	AppId     int64         `db:"app_id"`
	AppName   string        `db:"app_name"`
	Platform  string        `db:"platform"`
	Tokens    sql.NullInt64 `db:"tokens"`
	Status    string        `db:"status"`
	LatencyMs int64         `db:"latency_ms"`
	ErrorCode string        `db:"error_code"`
	CreatedAt int64         `db:"created_at"`
}
type Summary struct {
	Total         int64 `db:"total"`
	Succeeded     int64 `db:"succeeded"`
	AvgLatencyMs  int64 `db:"avg_latency_ms"`
	Tokens        int64 `db:"tokens"`
	UnknownTokens int64 `db:"unknown_tokens"`
}
type Calls struct {
	List              []CallRow
	Summary           Summary
	Apps, Departments []Option
}

func (s *Store) Calls(ctx context.Context, f CallFilter) (Calls, error) {
	var out Calls
	where := " WHERE c.created_at>=CURDATE()-INTERVAL ? DAY AND c.app_name<>''"
	args := []any{f.Days - 1}
	if f.RequestId != "" {
		where += " AND c.request_id=?"
		args = append(args, f.RequestId)
	}
	if !f.AllDepartments || f.DeptId != 0 {
		where += " AND c.dept_id=?"
		args = append(args, f.DeptId)
	}
	if f.AppId != 0 {
		where += " AND c.app_id=?"
		args = append(args, f.AppId)
	}
	if f.Status != "" {
		if f.Status == "unknown" || f.Status == "running" {
			where += " AND " + callStatus + "=?"
		} else {
			where += " AND c.status=?"
		}
		args = append(args, f.Status)
	}
	if f.Keyword != "" {
		where += " AND EXISTS(SELECT 1 FROM sys_user u WHERE u.id=c.owner_id AND INSTR(u.username,?)>0)"
		args = append(args, f.Keyword)
	}
	err := s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		if err := tx.QueryRowCtx(ctx, &out.Summary, `SELECT COUNT(*) AS total,COUNT(IF(c.status='succeeded',1,NULL)) AS succeeded,
 COALESCE(ROUND(AVG(IF(c.status='running',NULL,c.latency_ms))),0) AS avg_latency_ms,
 COALESCE(SUM(c.tokens),0) AS tokens,COUNT(*)-COUNT(c.tokens) AS unknown_tokens FROM ai_call c`+where, args...); err != nil {
			return err
		}
		if out.Summary.Total > f.Offset {
			if err := tx.QueryRowsCtx(ctx, &out.List, `SELECT c.id,c.request_id,c.thread_id,c.app_id,c.app_name,c.platform,COALESCE(u.username,'') AS username,
 COALESCE(d.name,'') AS dept_name,`+callStatus+` AS status,c.latency_ms,c.tokens,c.error_code,UNIX_TIMESTAMP(c.created_at) AS created_at
 FROM ai_call c LEFT JOIN sys_user u ON u.id=c.owner_id LEFT JOIN sys_dept d ON d.id=c.dept_id`+where+" ORDER BY c.created_at DESC,c.id DESC LIMIT ?,?", append(args, f.Offset, f.Limit)...); err != nil {
				return err
			}
		}
		if f.AllDepartments {
			if err := tx.QueryRowsCtx(ctx, &out.Departments, "SELECT id,name FROM sys_dept WHERE deleted_at IS NULL ORDER BY sort,id"); err != nil {
				return err
			}
			return tx.QueryRowsCtx(ctx, &out.Apps, "SELECT id,name FROM ai_app WHERE deleted=0 ORDER BY id")
		}
		if err := tx.QueryRowsCtx(ctx, &out.Departments, "SELECT id,name FROM sys_dept WHERE id=?", f.DeptId); err != nil {
			return err
		}
		// 应用可能已改名并转授其他部门。筛选项只取本部门时间窗内最后登记的调用快照。
		return tx.QueryRowsCtx(ctx, &out.Apps, `SELECT c.app_id AS id,c.app_name AS name FROM ai_call c
 JOIN (SELECT MAX(id) AS last_id FROM ai_call WHERE dept_id=? AND created_at>=CURDATE()-INTERVAL ? DAY AND app_name<>'' GROUP BY app_id) recent
 ON c.id=recent.last_id ORDER BY c.app_id`, f.DeptId, f.Days-1)
	})
	return out, err
}
