package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type UserRoleSnapshot struct {
	RoleIds []int64
	Version string
}

func readUserRoleSnapshot(ctx context.Context, session sqlx.Session, userId, deptId int64, lock bool) (UserRoleSnapshot, error) {
	var rows []struct {
		RoleId int64  `db:"role_id"`
		Domain string `db:"domain"`
	}
	query := "SELECT r.id AS role_id,g.v2 AS domain FROM casbin_rule g JOIN sys_role r ON r.code=g.v1 WHERE g.ptype='g' AND g.v0=? AND r.deleted_at IS NULL ORDER BY r.id,BINARY g.v2"
	if lock {
		query += " FOR UPDATE"
	}
	if err := session.QueryRowsCtx(ctx, &rows, query, fmt.Sprintf("user:%d", userId)); err != nil {
		return UserRoleSnapshot{}, err
	}
	// 用户与主部门也是绑定上下文。长度前缀保持域的字段边界，顺序由同一条查询确定。
	hash := sha256.New()
	fmt.Fprintf(hash, "%d/%d;", userId, deptId)
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		fmt.Fprintf(hash, "%d/%d:%s;", row.RoleId, len(row.Domain), row.Domain)
		if len(ids) == 0 || ids[len(ids)-1] != row.RoleId {
			ids = append(ids, row.RoleId)
		}
	}
	return UserRoleSnapshot{RoleIds: ids, Version: hex.EncodeToString(hash.Sum(nil))}, nil
}

func checkUserRoleSnapshot(ctx context.Context, session sqlx.Session, userId, deptId int64, expected string) error {
	if len(expected) != sha256.Size*2 {
		return fmt.Errorf("%w: 缺少有效的角色绑定版本", ErrInvalidMutation)
	}
	if _, err := hex.DecodeString(expected); err != nil {
		return ErrInvalidMutation
	}
	current, err := readUserRoleSnapshot(ctx, session, userId, deptId, true)
	if err != nil {
		return err
	}
	if current.Version != expected {
		return ErrUserRoleConflict
	}
	return nil
}
