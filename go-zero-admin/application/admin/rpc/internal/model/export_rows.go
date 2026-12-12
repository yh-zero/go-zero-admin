package model

import (
	"context"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 同一事务按主键倒序翻页。取数期间新增的审计不能挤入后续页，避免重复 COUNT 和深 OFFSET。
// visit 只做内存编码，超出行数或字节限制时立即终止事务。
func walkExportRows[T any](ctx context.Context, session sqlx.Session, query string, args []any, id func(*T) int64, visit func(*T) error) error {
	const batch = 256
	var before int64
	for {
		sql, params := query, args
		if before > 0 {
			sql += " AND id < ?"
			params = append(params, before)
		}
		var rows []*T
		if err := session.QueryRowsPartialCtx(ctx, &rows, sql+" ORDER BY id DESC LIMIT ?", append(params, batch)...); err != nil {
			return err
		}
		for _, row := range rows {
			if err := visit(row); err != nil {
				return err
			}
		}
		if len(rows) < batch {
			return nil
		}
		before = id(rows[len(rows)-1])
	}
}

func (m *customSysUserModel) WalkExportUsers(ctx context.Context, f UserListFilter, visit func(*UserRow) error) error {
	return m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		where, args, err := userListWhere(ctx, session.QueryRowsCtx, f)
		if err != nil {
			return err
		}
		const query = `SELECT id,username,nickname,real_name,email,phone,COALESCE(dept_id,0) AS dept_id,
 status,UNIX_TIMESTAMP(created_at) AS created_at FROM sys_user WHERE `
		return walkExportRows(ctx, session, query+where, args, func(row *UserRow) int64 { return row.Id }, visit)
	})
}

func (m *customSysAuditLogModel) WalkExportAudit(ctx context.Context, f AuditLogListFilter, visit func(*AuditLogRow) error) error {
	where, args, err := auditLogWhere(f)
	if err != nil {
		return err
	}
	// 不读取未导出的 params 大字段。
	const query = `SELECT id,COALESCE(user_id,0) AS user_id,dept_id,username,module,action,method,path,result,
 error_msg,ip,user_agent,duration_ms,UNIX_TIMESTAMP(created_at) AS created_at FROM sys_audit_log WHERE `
	return m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		return walkExportRows(ctx, session, query+where, args, func(row *AuditLogRow) int64 { return row.Id }, visit)
	})
}
