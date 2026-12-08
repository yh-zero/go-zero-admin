package model

import (
	"context"
	"encoding/json"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type ExportedUser struct {
	Id     int64 `json:"id"`
	DeptId int64 `json:"dept_id"`
}

// CheckExportedUserScope 在同一读事务内核对动作授权及每一行的原部门和当前归属。
func CheckExportedUserScope(ctx context.Context, conn sqlx.SqlConn, actor UserActor, rows []ExportedUser) error {
	return conn.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		scope, err := resolveUserScope(ctx, s.QueryRowsCtx, actor.WithAction("export", "POST", "/v1/sys/export/tasks"))
		if err != nil || len(rows) == 0 {
			return err
		}
		encoded, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		condition, scopeArgs := scope.clause()
		args := []any{string(encoded)}
		args = append(args, scopeArgs...)
		args = append(args, scopeArgs...)
		var count int64
		err = s.QueryRowCtx(ctx, &count, `WITH exported AS (
 SELECT id,dept_id FROM JSON_TABLE(?, '$[*]' COLUMNS(id BIGINT PATH '$.id', dept_id BIGINT PATH '$.dept_id')) AS entries
)
SELECT COUNT(*) FROM (SELECT id FROM exported WHERE `+condition+`) original
JOIN (SELECT id FROM sys_user WHERE deleted_at IS NULL AND `+condition+`) current_users ON current_users.id=original.id`, args...)
		if err != nil {
			return err
		}
		if count != int64(len(rows)) {
			return ErrDataScopeDenied
		}
		return nil
	})
}
