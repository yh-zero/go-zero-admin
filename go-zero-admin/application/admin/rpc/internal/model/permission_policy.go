package model

import (
	"context"
	"fmt"
	"slices"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

const policyBatchSize = 128

func rebuildRoleMenuPolicies(ctx context.Context, s sqlx.Session, roleId uint64) error {
	var code string
	if err := s.QueryRowCtx(ctx, &code, "SELECT code FROM sys_role WHERE id=? AND deleted_at IS NULL", roleId); err != nil {
		return err
	}
	return writeRolePolicies(ctx, s, []string{code})
}

// 仅接受当前事务已核对的角色编码。先按角色和部门域去重，避免同域用户数放大授权关联。
func writeRolePolicies(ctx context.Context, s sqlx.Session, codes []string) error {
	for batch := range slices.Chunk(codes, policyBatchSize) {
		args := make([]any, 0, len(batch))
		for _, code := range batch {
			if code != "super_admin" {
				args = append(args, code)
			}
		}
		if len(args) == 0 {
			continue
		}
		in := "(" + inPlaceholders(len(args)) + ")"
		if _, err := s.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE ptype='p' AND v0 IN "+in, args...); err != nil {
			return err
		}
		_, err := s.ExecCtx(ctx, `INSERT INTO casbin_rule (ptype,v0,v1,v2,v3,v4,v5)
SELECT DISTINCT 'p',r.code,g.domain,a.path,a.method,'',''
FROM (SELECT DISTINCT v1 AS code,v2 AS domain FROM casbin_rule WHERE ptype='g' AND v1 IN `+in+`) g
JOIN sys_role r ON r.code=g.code AND r.deleted_at IS NULL
JOIN sys_role_menu rm ON rm.role_id=r.id
JOIN sys_permission sp ON sp.menu_id=rm.menu_id
JOIN sys_api a ON a.id=sp.api_id
JOIN sys_menu m ON m.id=rm.menu_id AND m.deleted_at IS NULL AND m.status=1
ORDER BY r.code,g.domain,a.method,a.path`, args...)
		if err != nil {
			return fmt.Errorf("sync role menu policy: %w", err)
		}
	}
	return nil
}

func replaceMenuPermissions(ctx context.Context, s sqlx.Session, menuID int64, apiIDs []int64) error {
	if _, err := s.ExecCtx(ctx, "DELETE FROM sys_permission WHERE menu_id=?", menuID); err != nil {
		return err
	}
	ids := slices.Clone(apiIDs)
	slices.Sort(ids)
	for batch := range slices.Chunk(slices.Compact(ids), policyBatchSize) {
		args := []any{menuID}
		for _, id := range batch {
			if id <= 0 {
				return ErrInvalidMutation
			}
			args = append(args, id)
		}
		result, err := s.ExecCtx(ctx, "INSERT INTO sys_permission (menu_id,api_id) SELECT ?,id FROM sys_api WHERE id IN ("+inPlaceholders(len(batch))+")", args...)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != int64(len(batch)) {
			return fmt.Errorf("%w: API 不存在", ErrInvalidMutation)
		}
	}
	return nil
}

func rebuildAllRoleMenuPolicies(ctx context.Context, s sqlx.Session) error {
	var codes []string
	if err := s.QueryRowsCtx(ctx, &codes, "SELECT code FROM sys_role WHERE deleted_at IS NULL ORDER BY id"); err != nil {
		return err
	}
	return writeRolePolicies(ctx, s, codes)
}
