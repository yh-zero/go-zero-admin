package model

import (
	"context"
	"fmt"
	"slices"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type menuAPIBinding struct {
	ID         int64 `db:"api_id"`
	Registered bool  `db:"registered"`
}

// 在同一策略版本内比较映射、核验委派并重建受影响角色。
func updateMenuPolicies(ctx context.Context, s sqlx.Session, menuID int64, requested []int64, actor UserActor, statusChanged bool) error {
	return updateMenuPoliciesChecked(ctx, s, menuID, requested, actor, statusChanged, nil)
}

func updateMenuPoliciesChecked(ctx context.Context, s sqlx.Session, menuID int64, requested []int64, actor UserActor, statusChanged bool, expected *MenuPatch) error {
	if requested == nil && !statusChanged {
		return nil
	}
	requested = slices.Clone(requested)
	slices.Sort(requested)
	requested = slices.Compact(requested)
	if len(requested) > 0 && requested[0] <= 0 {
		return ErrInvalidMutation
	}
	var existing []menuAPIBinding
	if err := s.QueryRowsCtx(ctx, &existing, "SELECT p.api_id,(a.id IS NOT NULL) AS registered FROM sys_permission p LEFT JOIN sys_api a ON a.id=p.api_id WHERE p.menu_id=? ORDER BY p.api_id", menuID); err != nil {
		return err
	}
	current := make([]int64, 0, len(existing))
	hasRoute := false
	for _, binding := range existing {
		if binding.Registered {
			hasRoute = true
		} else if _, retained := slices.BinarySearch(requested, binding.ID); retained {
			return fmt.Errorf("%w: API 不存在", ErrInvalidMutation)
		}
		current = append(current, binding.ID)
	}
	if expected != nil && expected.ApiIds != nil {
		before := slices.Clone(expected.ApiIds)
		slices.Sort(before)
		if !slices.Equal(current, slices.Compact(before)) {
			return ErrEditConflict
		}
	}
	changed := requested != nil && !slices.Equal(current, requested)
	// 启停会改变现有映射的授权，即使请求省略或原样回传关联。纯展示菜单不触发策略重建。
	if !changed && !(statusChanged && hasRoute) {
		return nil
	}

	var roles []*SysRole
	if err := s.QueryRowsCtx(ctx, &roles, "SELECT "+sysRoleRows+" FROM sys_role WHERE deleted_at IS NULL AND id IN (SELECT role_id FROM sys_role_menu WHERE menu_id=?) ORDER BY id", menuID); err != nil {
		return err
	}
	if len(roles) == 0 {
		if !changed {
			return nil
		}
		if err := checkUnassignedMenuRoutes(ctx, s, actor, current, requested); err != nil {
			return err
		}
		return replaceMenuPermissions(ctx, s, menuID, requested)
	}
	// 同一事务只读取一次操作者身份和分配策略，仍按角色逐项核验路由和委派范围。
	policies, err := roleMenuAssignmentPolicies(ctx, s, actor)
	if err != nil {
		return err
	}
	super, err := isSuperAdmin(ctx, s, actor.UserId)
	if err != nil {
		return err
	}
	for _, role := range roles {
		if err := checkRoleMenuRoute(policies, role.Id); err != nil {
			return err
		}
		if !super {
			if err := checkNonAdminRoleDelegation(ctx, s, role, actor); err != nil {
				return err
			}
		}
	}
	if changed {
		if err := replaceMenuPermissions(ctx, s, menuID, requested); err != nil {
			return err
		}
	}
	codes := make([]string, 0, len(roles))
	for _, role := range roles {
		// 前一次校验包含停用菜单的映射和重建前的策略，只有更换映射才需再次核验。
		if changed && !super {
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
