package model

import (
	"context"

	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SysPermissionModel = (*customSysPermissionModel)(nil)

type (
	SysPermissionModel interface {
		ListByMenuIDs(ctx context.Context, menuIDs []int64) ([]PermissionRoute, error)
		ReplaceForMenu(ctx context.Context, menuID int64, apiIDs []int64) error
		DeleteByMenuID(ctx context.Context, menuID int64) error
	}
	customSysPermissionModel struct{ *defaultSysPermissionModel }
	PermissionRoute          struct {
		MenuID int64  `db:"menu_id"`
		ApiID  int64  `db:"api_id"`
		Method string `db:"method"`
		Path   string `db:"path"`
	}
)

func NewSysPermissionModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) SysPermissionModel {
	return &customSysPermissionModel{defaultSysPermissionModel: newSysPermissionModel(conn, c, opts...)}
}

func (m *customSysPermissionModel) ListByMenuIDs(ctx context.Context, menuIDs []int64) ([]PermissionRoute, error) {
	if len(menuIDs) == 0 {
		return []PermissionRoute{}, nil
	}
	args := make([]any, len(menuIDs))
	for i, id := range menuIDs {
		args[i] = id
	}
	var rows []PermissionRoute
	err := m.QueryRowsNoCacheCtx(ctx, &rows, "SELECT p.menu_id,p.api_id,a.method,a.path FROM sys_permission p JOIN sys_api a ON a.id=p.api_id WHERE p.menu_id IN ("+inPlaceholders(len(args))+") ORDER BY p.menu_id,p.api_id", args...)
	return rows, err
}

func (m *customSysPermissionModel) ReplaceForMenu(ctx context.Context, menuID int64, apiIDs []int64) error {
	return m.TransactCtx(ctx, withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		if err := replaceMenuPermissions(ctx, s, menuID, apiIDs); err != nil {
			return err
		}
		return rebuildAllRoleMenuPolicies(ctx, s)
	}))
}

func (m *customSysPermissionModel) DeleteByMenuID(ctx context.Context, menuID int64) error {
	return m.ReplaceForMenu(ctx, menuID, nil)
}
