package model

import (
	"context"
	"errors"
	"slices"
)

type AccessCheck struct {
	Granted, Menu, Workspace, Stream, Visible bool
}

// 仅启用限额时预检，未授权请求不可探测或占用应用额度。认领事务内仍复核授权。
func (s *Store) CheckTarget(ctx context.Context, sc Scope, appId, version int64) error {
	where, args := sc.visible()
	var current int64
	if err := s.db.QueryRowCtx(ctx, &current, "SELECT a.version"+boundFrom+where+" AND a.id=?", append(args, appId)...); err != nil {
		return err
	}
	if version > 0 && current != version {
		return ErrConflict
	}
	return nil
}

// CheckAccess 只为超管诊断当前分配。接口策略与应用角色可来自不同的有效角色，
// 因此沿用实际请求的 Authorize，不能从某一个角色推断成员的最终权限。
func (s *Store) CheckAccess(ctx context.Context, app, user, dept int64) (AccessCheck, error) {
	var result AccessCheck
	var grants []int64
	if err := s.db.QueryRowsCtx(ctx, &grants, "SELECT role_id FROM ai_app_role WHERE app_id=?", app); err != nil {
		return result, err
	}
	result.Granted = len(grants) > 0
	if user == 0 {
		return result, nil
	}
	// 预检是显式选部门。与 API 的 X-Dept-Id: 0 一致，超管也不能跳过已分配的主部门。
	if dept == 0 {
		var unassigned bool
		if err := s.db.QueryRowCtx(ctx, &unassigned, "SELECT EXISTS(SELECT 1 FROM sys_user WHERE id=? AND status=1 AND deleted_at IS NULL AND COALESCE(dept_id,0)=0)", user); err != nil {
			return result, err
		}
		if !unassigned {
			return result, nil
		}
	}
	sc, err := s.Authorize(ctx, user, dept, "GET", "/workspace")
	if err != nil && !errors.Is(err, ErrNotFound) {
		return result, err
	}
	result.Workspace = err == nil
	_, err = s.Authorize(ctx, user, dept, "POST", "/messages/stream")
	if err != nil && !errors.Is(err, ErrNotFound) {
		return result, err
	}
	result.Stream = err == nil
	result.Visible = sc.Admin || slices.ContainsFunc(grants, func(id int64) bool { return slices.Contains(sc.Roles, id) })
	if len(sc.Roles) == 0 {
		return result, nil
	}
	// 与前端路由一致，隐藏入口仍可直达。使用按钮按权限码精确匹配。
	query := `SELECT COALESCE(MAX(m.type=2 AND TRIM(TRAILING '/' FROM m.path)=CAST('/ai/chat' AS BINARY))
 AND MAX(m.type=3 AND m.perm_code=CAST('ai:chat:use' AS BINARY)),0)
 FROM sys_menu m JOIN sys_role_menu rm ON rm.menu_id=m.id
 WHERE m.status=1 AND m.deleted_at IS NULL AND rm.role_id IN (` + placeholders(len(sc.Roles)) + `)`
	err = s.db.QueryRowCtx(ctx, &result.Menu, query, ids(sc.Roles)...)
	return result, err
}
