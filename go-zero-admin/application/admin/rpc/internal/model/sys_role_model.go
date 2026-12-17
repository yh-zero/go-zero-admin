package model

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/casbinauth"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SysRoleModel = (*customSysRoleModel)(nil)

var ErrRoleMenuConflict = errors.New("角色授权已变更")
var ErrRoleMenuAssignmentDenied = errors.New("缺少该角色的分配菜单权限")

const roleMenuIdsQuery = "SELECT rm.menu_id FROM sys_role_menu rm JOIN sys_menu m ON rm.menu_id=m.id WHERE rm.role_id=? AND m.deleted_at IS NULL ORDER BY rm.menu_id"

type (
	// SysRoleModel is an interface to be customized, add more methods here,
	// and implement the added methods in customSysRoleModel.
	SysRoleModel interface {
		sysRoleModel
		// ListRolePage 分页查有效角色
		ListRolePage(ctx context.Context, f RoleListFilter, page, pageSize int64) ([]*RoleRow, int64, error)
		// ListMenuIdsByRole 查角色已授权的有效菜单 ID
		ListMenuIdsByRole(ctx context.Context, roleId int64) ([]int64, error)
		// ListMenuIdsByRoleIds 批量查多个角色的有效菜单 ID（替代逐角色 N+1）
		ListMenuIdsByRoleIds(ctx context.Context, roleIds []int64) (map[int64][]int64, error)
		// CountUsersByRoleCodes 按角色码统计用户数（casbin g 规则）
		CountUsersByRoleCodes(ctx context.Context, roleCodes []string) (map[string]int64, error)
		CreateWithMenus(ctx context.Context, role *SysRole, menuIds []int64, actor UserActor) error
		UpdatePartial(ctx context.Context, roleId uint64, patch RolePatch) error
		MenuImpact(ctx context.Context, roleCode string, viewer RoleImpactViewer) (*adminpb.RoleMenuImpact, error)
		ReplaceMenus(ctx context.Context, roleId uint64, expectedMenuIds, menuIds []int64, impact *RoleImpactCheck, actor UserActor) error
		SoftDeleteWithRelations(ctx context.Context, roleId uint64, actor UserActor) error
	}

	customSysRoleModel struct {
		*defaultSysRoleModel
	}
)

// RoleListFilter 角色列表筛选（空值/0 不过滤）
type RoleListFilter struct {
	Name   string
	Code   string
	Status int64
}

// RoleRow 角色列表行（时间列 UNIX_TIMESTAMP 转 int64，带 AS 别名）
type RoleRow struct {
	Id              int64  `db:"id"`
	Name            string `db:"name"`
	Code            string `db:"code"`
	Description     string `db:"description"`
	DataScope       string `db:"data_scope"`
	ReadDataScope   string `db:"read_data_scope"`
	WriteDataScope  string `db:"write_data_scope"`
	ExportDataScope string `db:"export_data_scope"`
	Sort            int32  `db:"sort"`
	Status          int32  `db:"status"`
	CreatedAt       int64  `db:"created_at"`
	UpdatedAt       int64  `db:"updated_at"`
}

// NewSysRoleModel returns a model for the database table.
func NewSysRoleModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) SysRoleModel {
	return &customSysRoleModel{
		defaultSysRoleModel: &defaultSysRoleModel{
			CachedConn: newTransitionConn(conn, c, opts...),
			table:      "`sys_role`",
		},
	}
}

func lockRole(ctx context.Context, s sqlx.Session, roleId uint64) (*SysRole, error) {
	var role SysRole
	if err := s.QueryRowCtx(ctx, &role, "SELECT "+sysRoleRows+" FROM sys_role WHERE id=? AND deleted_at IS NULL FOR UPDATE", roleId); err != nil {
		return nil, err
	}
	return &role, nil
}

func RoleMenuOperationPath(roleID uint64) string {
	return fmt.Sprintf("/v1/sys/role/%d/menus", roleID)
}

// 与角色更新共用事务中的策略版本，避免已撤销的分配权被旧的 RPC 快照接受。
func checkRoleMenuAssignment(ctx context.Context, s sqlx.Session, roleID uint64, actor UserActor) error {
	policies, err := roleMenuAssignmentPolicies(ctx, s, actor)
	if err != nil {
		return err
	}
	return checkRoleMenuRoute(policies, roleID)
}

func roleMenuAssignmentPolicies(ctx context.Context, s sqlx.Session, actor UserActor) ([]UserRoleScope, error) {
	if actor.UserId <= 0 || actor.DeptId < 0 {
		return nil, ErrRoleMenuAssignmentDenied
	}
	domain := fmt.Sprintf("dept:%d", actor.DeptId)
	return queryScopePolicies(ctx, s.QueryRowsCtx, actor.UserId, http.MethodPost, []string{domain}, true)
}

func checkRoleMenuRoute(policies []UserRoleScope, roleID uint64) error {
	route := delegationRoute{Method: http.MethodPost, Path: RoleMenuOperationPath(roleID)}
	for _, policy := range policies {
		if policyCoversRoute(policy, route) {
			return nil
		}
	}
	return ErrRoleMenuAssignmentDenied
}

func replaceRoleMenus(ctx context.Context, s sqlx.Session, roleId uint64, current, menuIds []int64) error {
	seen := make(map[int64]bool, len(menuIds))
	ids := make([]int64, 0, len(menuIds))
	for _, id := range menuIds {
		if id <= 0 {
			return fmt.Errorf("%w: 菜单不存在", ErrInvalidMutation)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	// 新旧菜单按主键固定顺序一次加锁，避免不同角色交换菜单时分别持有对方需要的锁。
	lockIDs := slices.Concat(current, ids)
	slices.Sort(lockIDs)
	lockIDs = slices.Compact(lockIDs)
	if len(lockIDs) > 0 {
		var rows []struct {
			Id int64 `db:"id"`
		}
		args := make([]any, 0, len(lockIDs))
		for _, id := range lockIDs {
			args = append(args, id)
		}
		if err := s.QueryRowsCtx(ctx, &rows, "SELECT id FROM sys_menu WHERE id IN ("+inPlaceholders(len(lockIDs))+") AND deleted_at IS NULL ORDER BY id FOR UPDATE", args...); err != nil {
			return err
		}
		if len(rows) != len(lockIDs) {
			exists := make(map[int64]bool, len(rows))
			for _, row := range rows {
				exists[row.Id] = true
			}
			// 菜单子树删除不锁角色；若发生在快照读取之后，也须回报原授权已变化。
			for _, id := range current {
				if !exists[id] {
					return ErrRoleMenuConflict
				}
			}
			return fmt.Errorf("%w: 菜单不存在", ErrInvalidMutation)
		}
	}
	if _, err := s.ExecCtx(ctx, "DELETE FROM sys_role_menu WHERE role_id=?", roleId); err != nil {
		return err
	}
	for batch := range slices.Chunk(ids, policyBatchSize) {
		args := make([]any, 0, 2*len(batch))
		for _, id := range batch {
			args = append(args, roleId, id)
		}
		values := strings.TrimSuffix(strings.Repeat("(?,?),", len(batch)), ",")
		if _, err := s.ExecCtx(ctx, "INSERT INTO sys_role_menu (role_id,menu_id) VALUES "+values, args...); err != nil {
			return err
		}
	}
	return rebuildRoleMenuPolicies(ctx, s, roleId)
}

func (m *customSysRoleModel) invalidateRole(ctx context.Context, role *SysRole) error {
	return m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysRoleIdPrefix, role.Id), cacheGozeroAdminSysRoleCodePrefix+role.Code)
}

// 两个入口都先锁角色，再在事务中首次读取快照。此处不锁菜单或关联范围，避免不同角色换菜单时互锁。
func replaceRoleMenusIfCurrent(ctx context.Context, s sqlx.Session, roleId uint64, expectedMenuIds, menuIds []int64) error {
	expected := slices.Clone(expectedMenuIds)
	slices.Sort(expected)
	if len(expected) > 0 && expected[0] <= 0 {
		return ErrInvalidMutation
	}
	var current []int64
	if err := s.QueryRowsCtx(ctx, &current, roleMenuIdsQuery, roleId); err != nil {
		return err
	}
	if !slices.Equal(slices.Compact(current), slices.Compact(expected)) {
		return ErrRoleMenuConflict
	}
	return replaceRoleMenus(ctx, s, roleId, current, menuIds)
}

func (m *customSysRoleModel) CreateWithMenus(ctx context.Context, role *SysRole, menuIds []int64, actor UserActor) error {
	if !casbinauth.ValidRoleCode(role.Code) {
		return fmt.Errorf("%w: 角色编码为空、包含无效空白或使用保留名称", ErrInvalidMutation)
	}
	status := int32(role.Status)
	if _, err := CreateStatus(&status); err != nil {
		return err
	}
	for _, field := range []*string{&role.ReadDataScope, &role.WriteDataScope, &role.ExportDataScope} {
		if *field == "" {
			*field = "INHERIT"
		}
	}
	if err := applyRolePatch(role, RolePatch{Name: &role.Name, DataScope: &role.DataScope,
		ReadDataScope: &role.ReadDataScope, WriteDataScope: &role.WriteDataScope, ExportDataScope: &role.ExportDataScope}); err != nil {
		return err
	}
	err := m.TransactCtx(ctx, withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		result, err := s.ExecCtx(ctx, "INSERT INTO sys_role (name,code,description,data_scope,read_data_scope,write_data_scope,export_data_scope,sort,status) VALUES (?,?,?,?,?,?,?,?,?)", role.Name, role.Code, role.Description, role.DataScope, role.ReadDataScope, role.WriteDataScope, role.ExportDataScope, role.Sort, role.Status)
		if err != nil {
			// 数据库排序规则还会拒绝与保留前缀重音等价的编码。
			var constraint *mysql.MySQLError
			if errors.As(err, &constraint) && constraint.Number == 3819 {
				return fmt.Errorf("%w: 角色字段违反数据库约束", ErrInvalidMutation)
			}
			return err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		role.Id = uint64(id)
		if len(menuIds) > 0 {
			if err := checkRoleMenuAssignment(ctx, s, role.Id, actor); err != nil {
				return err
			}
		}
		if err := replaceRoleMenus(ctx, s, role.Id, nil, menuIds); err != nil {
			return err
		}
		return checkRoleScopeDelegation(ctx, s, role, actor)
	}))
	if err != nil {
		return err
	}
	return committedCacheError(m.invalidateRole(ctx, role))
}

func (m *customSysRoleModel) UpdatePartial(ctx context.Context, roleId uint64, patch RolePatch) error {
	var role *SysRole
	err := m.TransactCtx(ctx, withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		var err error
		role, err = lockRole(ctx, s, roleId)
		if err != nil {
			return err
		}
		// 策略版本锁内复用同一次身份检查，仍分别核对变更前后的委派范围。
		admin, err := roleDelegationAdmin(ctx, s, patch.Actor)
		if err != nil {
			return err
		}
		if !admin {
			if err := checkNonAdminRoleDelegation(ctx, s, role, patch.Actor); err != nil {
				return err
			}
		}
		previousStatus := role.Status
		if err = applyRolePatch(role, patch); err != nil {
			return err
		}
		// 工作台权限可能由另一角色提供。重新启用会恢复全局应用授权，即使本角色没有菜单。
		if !admin && previousStatus != 1 && role.Status == 1 {
			var granted bool
			if err := s.QueryRowCtx(ctx, &granted, "SELECT EXISTS(SELECT 1 FROM ai_app_role WHERE role_id=?)", roleId); err != nil {
				return err
			}
			if granted {
				return ErrDataScopeDenied
			}
		}
		if _, err = s.ExecCtx(ctx, "UPDATE sys_role SET name=?,description=?,data_scope=?,read_data_scope=?,write_data_scope=?,export_data_scope=?,sort=?,status=? WHERE id=? AND deleted_at IS NULL", role.Name, role.Description, role.DataScope, role.ReadDataScope, role.WriteDataScope, role.ExportDataScope, role.Sort, role.Status, roleId); err != nil {
			return err
		}
		if patch.UpdateMenus {
			if err := checkRoleMenuAssignment(ctx, s, roleId, patch.Actor); err != nil {
				return err
			}
			if err := replaceRoleMenusIfCurrent(ctx, s, roleId, patch.ExpectedMenuIds, patch.MenuIds); err != nil {
				return err
			}
		}
		if admin {
			return nil
		}
		return checkNonAdminRoleDelegation(ctx, s, role, patch.Actor)
	}))
	if err != nil {
		return err
	}
	return committedCacheError(m.invalidateRole(ctx, role))
}

func (m *customSysRoleModel) ReplaceMenus(ctx context.Context, roleId uint64, expectedMenuIds, menuIds []int64, impact *RoleImpactCheck, actor UserActor) error {
	var roleCode string
	err := m.TransactCtx(ctx, withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		// 与分配角色、移动主部门和删除用户使用相同的锁顺序，使快照校验和保存原子完成。
		if impact != nil {
			if err := lockSuperAdminRole(ctx, s); err != nil {
				return err
			}
		}
		role, err := lockRole(ctx, s, roleId)
		if err != nil {
			return err
		}
		roleCode = role.Code
		if err := checkRoleMenuAssignment(ctx, s, roleId, actor); err != nil {
			return err
		}
		if impact != nil {
			current, err := readRoleMenuImpact(ctx, s, role, impact.Viewer)
			if err != nil {
				return err
			}
			if impact.Snapshot != current.Snapshot {
				return ErrRoleMenuConflict
			}
		}
		// 预览已校验原角色；旧客户端也须在删除原菜单前通过相同的校验。
		if impact == nil || impact.Viewer.UserID != actor.UserId || impact.Viewer.DeptID != actor.DeptId {
			if err := checkRoleScopeDelegation(ctx, s, role, actor); err != nil {
				return err
			}
		}
		if err := replaceRoleMenusIfCurrent(ctx, s, roleId, expectedMenuIds, menuIds); err != nil {
			return err
		}
		return checkRoleScopeDelegation(ctx, s, role, actor)
	}))
	if err != nil {
		return err
	}
	return committedCacheError(m.invalidateRole(ctx, &SysRole{Id: roleId, Code: roleCode}))
}

func (m *customSysRoleModel) SoftDeleteWithRelations(ctx context.Context, roleId uint64, actor UserActor) error {
	var role *SysRole
	err := m.TransactCtx(ctx, withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		var err error
		role, err = lockRole(ctx, s, roleId)
		if err != nil {
			return err
		}
		if role.Code == "super_admin" {
			return fmt.Errorf("%w: 超级管理员角色不能删除", ErrInvalidMutation)
		}
		if err := checkRoleScopeDelegation(ctx, s, role, actor); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "UPDATE sys_role SET deleted_at=NOW() WHERE id=? AND deleted_at IS NULL", roleId); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "DELETE FROM sys_role_menu WHERE role_id=?", roleId); err != nil {
			return err
		}
		_, err = s.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE (ptype='p' AND v0=?) OR (ptype='g' AND v1=?)", role.Code, role.Code)
		return err
	}))
	if err != nil {
		return err
	}
	return committedCacheError(m.invalidateRole(ctx, role))
}

func (m *customSysRoleModel) ListRolePage(ctx context.Context, f RoleListFilter, page, pageSize int64) ([]*RoleRow, int64, error) {
	where := "deleted_at IS NULL"
	var args []any
	if f.Name != "" {
		where += " AND name LIKE ?"
		args = append(args, "%"+f.Name+"%")
	}
	if f.Code != "" {
		where += " AND code LIKE ?"
		args = append(args, "%"+f.Code+"%")
	}
	if f.Status > 0 {
		where += " AND status=?"
		args = append(args, f.Status)
	}
	var total int64
	if err := m.QueryRowNoCacheCtx(ctx, &total, "SELECT COUNT(*) FROM sys_role WHERE "+where, args...); err != nil {
		return nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	var rows []*RoleRow
	err := m.QueryRowsNoCacheCtx(ctx, &rows,
		"SELECT id, name, code, description, data_scope, read_data_scope, write_data_scope, export_data_scope, sort, status, "+
			"UNIX_TIMESTAMP(created_at) AS created_at, UNIX_TIMESTAMP(updated_at) AS updated_at "+
			"FROM sys_role WHERE "+where+" ORDER BY sort, id LIMIT ? OFFSET ?",
		append(args, pageSize, (page-1)*pageSize)...)
	return rows, total, err
}

func (m *customSysRoleModel) ListMenuIdsByRole(ctx context.Context, roleId int64) ([]int64, error) {
	ids := make([]int64, 0)
	// 只统计仍有效的菜单，软删菜单的授权残留不回显
	err := m.QueryRowsNoCacheCtx(ctx, &ids,
		roleMenuIdsQuery,
		roleId)
	return ids, err
}

func (m *customSysRoleModel) ListMenuIdsByRoleIds(ctx context.Context, roleIds []int64) (map[int64][]int64, error) {
	result := make(map[int64][]int64, len(roleIds))
	if len(roleIds) == 0 {
		return result, nil
	}
	args := make([]any, 0, len(roleIds))
	for _, id := range roleIds {
		args = append(args, id)
	}
	type row struct {
		RoleId int64 `db:"role_id"`
		MenuId int64 `db:"menu_id"`
	}
	var rows []row
	err := m.QueryRowsNoCacheCtx(ctx, &rows,
		"SELECT rm.role_id, rm.menu_id FROM sys_role_menu rm JOIN sys_menu m ON rm.menu_id=m.id WHERE rm.role_id IN ("+inPlaceholders(len(roleIds))+") AND m.deleted_at IS NULL ORDER BY rm.role_id, rm.menu_id",
		args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		result[r.RoleId] = append(result[r.RoleId], r.MenuId)
	}
	return result, nil
}

func (m *customSysRoleModel) CountUsersByRoleCodes(ctx context.Context, roleCodes []string) (map[string]int64, error) {
	counts := make(map[string]int64, len(roleCodes))
	if len(roleCodes) == 0 {
		return counts, nil
	}
	args := make([]any, 0, len(roleCodes))
	for _, code := range roleCodes {
		args = append(args, code)
	}
	type row struct {
		RoleCode string `db:"role_code"`
		Cnt      int64  `db:"cnt"`
	}
	var rows []row
	err := m.QueryRowsNoCacheCtx(ctx, &rows,
		"SELECT v1 AS role_code, COUNT(DISTINCT v0) AS cnt FROM casbin_rule WHERE ptype='g' AND v0 LIKE 'user:%' AND v1 IN ("+inPlaceholders(len(roleCodes))+") GROUP BY v1",
		args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		counts[r.RoleCode] = r.Cnt
	}
	return counts, nil
}
