package model

import (
	"context"
	"errors"
	"slices"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/exportcsv"
)

const exportBatchSize = 256

// 同一事务按主键倒序翻页。取数期间新增的审计不能挤入后续页，避免重复 COUNT 和深 OFFSET。
// visit 只做内存编码，超出行数或字节限制时立即终止事务。
func walkExportRows[T any](ctx context.Context, session sqlx.Session, query string, args []any, id func(*T) int64, visit func(*T) error) error {
	var before int64
	for {
		sql, params := query, args
		if before > 0 {
			sql += " AND id < ?"
			params = append(params, before)
		}
		var rows []*T
		if err := session.QueryRowsPartialCtx(ctx, &rows, sql+" ORDER BY id DESC LIMIT ?", append(params, exportBatchSize)...); err != nil {
			return err
		}
		for _, row := range rows {
			if err := visit(row); err != nil {
				return err
			}
		}
		if len(rows) < exportBatchSize {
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
		if f.Module == "" || f.Action != "" {
			return walkExportRows(ctx, session, query+where, args, func(row *AuditLogRow) int64 { return row.Id }, visit)
		}
		// 只限定模块而未限定动作时，(module, action) 索引不能按 id 输出。
		// 先无序取有限的主键，避免末页为凑满一批而沿主键反向扫描全部历史。
		var ids []int64
		if err := session.QueryRowsCtx(ctx, &ids, "SELECT id FROM sys_audit_log WHERE "+where+" LIMIT ?", append(args, exportcsv.MaxRows+1)...); err != nil {
			return err
		}
		if len(ids) > exportcsv.MaxRows {
			return exportcsv.ErrTooManyRows
		}
		slices.Sort(ids)
		slices.Reverse(ids)
		for batch := range slices.Chunk(ids, exportBatchSize) {
			params := make([]any, len(batch))
			for i, id := range batch {
				params[i] = id
			}
			var rows []*AuditLogRow
			if err := session.QueryRowsPartialCtx(ctx, &rows, query+"id IN ("+inPlaceholders(len(batch))+") ORDER BY id DESC", params...); err != nil {
				return err
			}
			if len(rows) != len(batch) {
				return errors.New("审计导出快照不完整")
			}
			for _, row := range rows {
				if err := visit(row); err != nil {
					return err
				}
			}
		}
		return ctx.Err()
	})
}
