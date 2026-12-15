package model

import (
	"context"
	"fmt"
	"slices"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 在同一策略版本内比较映射、核验委派并重建受影响角色。省略和原样回传均保留原授权。
func updateMenuPolicies(ctx context.Context, s sqlx.Session, menuID int64, requested []int64, actor UserActor, statusChanged bool) error {
	var current []int64
	changed := false
	if requested != nil {
		requested = slices.Clone(requested)
		slices.Sort(requested)
		requested = slices.Compact(requested)
		if len(requested) > 0 && requested[0] <= 0 {
			return ErrInvalidMutation
		}
		var existing []struct {
			ID         int64 `db:"api_id"`
			Registered bool  `db:"registered"`
		}
		if err := s.QueryRowsCtx(ctx, &existing, "SELECT p.api_id,(a.id IS NOT NULL) AS registered FROM sys_permission p LEFT JOIN sys_api a ON a.id=p.api_id WHERE p.menu_id=? ORDER BY p.api_id", menuID); err != nil {
			return err
		}
		for _, binding := range existing {
			if _, requestedAgain := slices.BinarySearch(requested, binding.ID); !binding.Registered && requestedAgain {
				return fmt.Errorf("%w: API 不存在", ErrInvalidMutation)
			}
			current = append(current, binding.ID)
		}
		changed = !slices.Equal(current, requested)
	}
	if !changed && !statusChanged {
		return nil
	}

	var roles []*SysRole
	if err := s.QueryRowsCtx(ctx, &roles, "SELECT "+sysRoleRows+" FROM sys_role WHERE deleted_at IS NULL AND id IN (SELECT role_id FROM sys_role_menu WHERE menu_id=?) ORDER BY id", menuID); err != nil {
		return err
	}
	// 同一事务只读取一次操作者身份和分配策略，仍按角色逐项核验路由和委派范围。
	checkScope := false
	if changed {
		if len(roles) == 0 {
			if err := checkUnassignedMenuRoutes(ctx, s, actor, current, requested); err != nil {
				return err
			}
			return replaceMenuPermissions(ctx, s, menuID, requested)
		}
		policies, err := roleMenuAssignmentPolicies(ctx, s, actor)
		if err != nil {
			return err
		}
		super, err := isSuperAdmin(ctx, s, actor.UserId)
		if err != nil {
			return err
		}
		checkScope = !super
		for _, role := range roles {
			if err := checkRoleMenuRoute(policies, role.Id); err != nil {
				return err
			}
			if checkScope {
				if err := checkNonAdminRoleDelegation(ctx, s, role, actor); err != nil {
					return err
				}
			}
		}
		if err := replaceMenuPermissions(ctx, s, menuID, requested); err != nil {
			return err
		}
	}
	codes := make([]string, 0, len(roles))
	for _, role := range roles {
		if checkScope {
			if err := checkNonAdminRoleDelegation(ctx, s, role, actor); err != nil {
				return err
			}
		}
		codes = append(codes, role.Code)
	}
	return writeRolePolicies(ctx, s, codes)
}

// 尚未绑定角色的菜单没有受授范围，仍只允许维护本人可委派的接口。
func checkUnassignedMenuRoutes(ctx context.Context, s sqlx.Session, actor UserActor, current, requested []int64) error {
	if actor.UserId <= 0 || actor.DeptId < 0 {
		return ErrDataScopeDenied
	}
	super, err := isSuperAdmin(ctx, s, actor.UserId)
	if err != nil || super {
		return err
	}
	policies, err := queryScopePolicies(ctx, s.QueryRowsCtx, actor.UserId, "", []string{fmt.Sprintf("dept:%d", actor.DeptId)}, true)
	if err != nil {
		return err
	}
	var args []any
	for _, id := range current {
		if _, retained := slices.BinarySearch(requested, id); !retained {
			args = append(args, id)
		}
	}
	for _, id := range requested {
		if _, existed := slices.BinarySearch(current, id); !existed {
			args = append(args, id)
		}
	}
	var routes []delegationRoute
	if err := s.QueryRowsCtx(ctx, &routes, "SELECT method,path FROM sys_api WHERE id IN ("+inPlaceholders(len(args))+")", args...); err != nil {
		return err
	}
	for _, route := range routes {
		if !simpleDelegationPath(route.Path) || !slices.ContainsFunc(policies, func(p UserRoleScope) bool { return policyCoversRoute(p, route) }) {
			return ErrDataScopeDenied
		}
	}
	return nil
}
