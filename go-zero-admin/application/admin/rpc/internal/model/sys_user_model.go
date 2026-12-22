package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SysUserModel = (*customSysUserModel)(nil)

type (
	// SysUserModel is an interface to be customized, add more methods here,
	// and implement the added methods in customSysUserModel.
	SysUserModel interface {
		sysUserModel
		ReadAccessContext(ctx context.Context, userID int64) (*AccessContext, error)
		ResolveAccessContext(ctx context.Context, userID int64, selectedDeptID *int64) (*AccessContext, error)
		FindCurrent(ctx context.Context, id uint64) (*SysUser, error)
		WalkExportUsers(ctx context.Context, f UserListFilter, visit func(*UserRow) error) error
		// ListUserPage 分页查有效用户
		ListUserPage(ctx context.Context, f UserListFilter, page, pageSize int64) ([]*UserRow, int64, error)
		DescribeUserScope(ctx context.Context, actor UserActor) (UserScopeDescription, error)
		ImportUsers(ctx context.Context, actor UserActor, candidates []UserImportCandidate, confirmRows []int64) (map[int64]error, error)
		FindScopedUser(ctx context.Context, userId int64, actor UserActor) (*SysUser, error)
		FindScopedUserDetail(ctx context.Context, userId int64, actor UserActor) (*SysUser, UserRoleSnapshot, error)
		UpdateLastLogin(ctx context.Context, userId uint64, ip string) error
		WithLoginUser(ctx context.Context, userId uint64, expectedHash string, issue func(context.Context, *SysUser) error) error
		FindOneByUsernameForLogin(ctx context.Context, username string) (*SysUser, error)
		RecordLoginFailure(ctx context.Context, userId uint64, maxFailures int, lockSeconds int64) (bool, int64, error)
		UnlockLogin(ctx context.Context, userId int64, actor UserActor) error
		UpdatePassword(ctx context.Context, userId uint64, actor UserActor, expectedHash, newHash string, revoke func(context.Context, int64) error) error
		CreateWithRoles(ctx context.Context, user *SysUser, actor UserActor, roleIds []int64) error
		UpdatePartial(ctx context.Context, userId int64, actor UserActor, patch UserPatch) error
		ListUserRoleIds(ctx context.Context, userIds []int64) (map[int64][]int64, error)
		IsSuperAdmin(ctx context.Context, userId int64) (bool, error)
		DeleteWithRoles(ctx context.Context, userId int64, actor UserActor, canReleaseAvatar bool) error
		ReconcileAvatar(ctx context.Context, userId int64, reconcile func(context.Context, int64) error) error
	}

	customSysUserModel struct {
		*defaultSysUserModel
		allUserCount countGroup
	}
)

var (
	ErrInvalidMutation          = errors.New("参数不合法")
	ErrRoleAssignmentForbidden  = errors.New("仅超级管理员可以分配角色")
	ErrUserRoleConflict         = errors.New("用户角色绑定已变更，请重新加载用户资料")
	ErrLastSuperAdmin           = errors.New("不能移除或停用最后一个超级管理员")
	ErrUserDisabled             = errors.New("用户已停用")
	ErrPasswordChanged          = errors.New("密码已变化")
	ErrAccountLocked            = errors.New("账号已临时锁定")
	ErrDataScopeDenied          = errors.New("没有目标用户的数据权限")
	ErrUsernameExists           = errors.New("用户名已存在")
	ErrAvatarReleaseUnavailable = errors.New("用户已绑定头像，请启用文件服务后再删除")
)

// OwnAccount 仅由个人资料/自助改密服务设置，不从 HTTP 或客户端 Actor 接收。
type UserActor struct {
	UserId, DeptId int64
	OwnAccount     bool
	Action         UserScopeAction
}

type userDataScope struct {
	actor                              UserActor
	all, self, department, descendants bool
	departmentPath                     string
}

type scopeQuery func(context.Context, any, string, ...any) error

type UserRoleScope struct {
	RoleID          int64  `db:"role_id"`
	ScopeDomain     string `db:"scope_domain"`
	Code            string `db:"code"`
	DataScope       string `db:"data_scope"`
	ReadDataScope   string `db:"read_data_scope"`
	WriteDataScope  string `db:"write_data_scope"`
	ExportDataScope string `db:"export_data_scope"`
	PolicyMethod    string `db:"policy_method"`
	PolicyPath      string `db:"policy_path"`
	Domain          string `db:"domain"`
	DepartmentPath  string `db:"department_path"`
}

func resolveUserScope(ctx context.Context, query scopeQuery, actor UserActor) (userDataScope, error) {
	scope := userDataScope{actor: actor}
	if actor.UserId <= 0 || actor.DeptId < 0 {
		return scope, ErrDataScopeDenied
	}
	if actor.OwnAccount {
		var rows []struct {
			Id int64 `db:"id"`
		}
		if err := query(ctx, &rows, "SELECT id FROM sys_user WHERE id=? AND status=1 AND deleted_at IS NULL", actor.UserId); err != nil {
			return scope, err
		}
		if len(rows) != 1 {
			return scope, ErrDataScopeDenied
		}
		scope.self = true
		return scope, nil
	}
	scope, _, err := loadUserRoleScope(ctx, query, scope)
	return scope, err
}

func loadUserRoleScope(ctx context.Context, query scopeQuery, scope userDataScope) (userDataScope, []UserRoleScope, error) {
	actor := scope.actor
	rows, err := userRolePolicies(ctx, query, actor, actor.Action.Method)
	if err != nil {
		return scope, nil, err
	}
	roles := make([]UserRoleScope, 0, len(rows))
	for _, role := range rows {
		scope.includeRole(role, actor.Action)
		if len(roles) == 0 || roles[len(roles)-1].Code != role.Code || roles[len(roles)-1].Domain != role.Domain {
			roles = append(roles, role)
		}
	}
	if !scope.all && !scope.self && !scope.department && !scope.descendants {
		return scope, roles, ErrDataScopeDenied
	}
	return scope, roles, nil
}

func userRolePolicies(ctx context.Context, query scopeQuery, actor UserActor, method string) ([]UserRoleScope, error) {
	domain := fmt.Sprintf("dept:%d", actor.DeptId)
	return queryScopePolicies(ctx, query, actor.UserId, method, []string{domain}, false)
}

// 通过有类型的域表统一核对主部门、附加部门及全局绑定，委派多个部门时也只需一次查询。
func queryScopePolicies(ctx context.Context, query scopeQuery, userID int64, method string, domains []string, includeDirect bool) ([]UserRoleScope, error) {
	encoded, err := json.Marshal(domains)
	if err != nil {
		return nil, err
	}
	statement := `WITH actor AS (
 SELECT id,dept_id FROM sys_user WHERE id=? AND status=1 AND deleted_at IS NULL
), bindings AS (
 SELECT r.id AS role_id,r.code,r.data_scope,r.read_data_scope,r.write_data_scope,r.export_data_scope,g.v2 AS domain
 FROM actor a JOIN casbin_rule g ON g.ptype=CAST('g' AS BINARY) AND g.v0=CAST(CONCAT('user:',a.id) AS BINARY)
 AND g.v3='' AND g.v4='' AND g.v5='' JOIN sys_role r ON r.code=g.v1 AND r.status=1 AND r.deleted_at IS NULL
), eligible AS (
 SELECT DISTINCT selected.domain AS scope_domain,a.id AS user_id,COALESCE(d.path,'') AS department_path
 FROM JSON_TABLE(?, '$[*]' COLUMNS(domain VARCHAR(100) PATH '$')) selected CROSS JOIN actor a
 LEFT JOIN sys_dept d ON d.id=CAST(NULLIF(SUBSTRING(selected.domain,6),'') AS UNSIGNED) AND d.status=1 AND d.deleted_at IS NULL
 LEFT JOIN sys_dept primary_dept ON primary_dept.id=a.dept_id AND primary_dept.status=1 AND primary_dept.deleted_at IS NULL
 LEFT JOIN bindings member ON member.domain=CAST(selected.domain AS BINARY) OR (member.code='super_admin' AND member.domain='*')
 WHERE selected.domain='*' OR (selected.domain='dept:0' AND (primary_dept.id IS NULL OR member.code='super_admin'))
 OR (d.id IS NOT NULL AND (a.dept_id=d.id OR member.role_id IS NOT NULL))
)
SELECT e.scope_domain,r.role_id,r.code,r.data_scope,r.read_data_scope,r.write_data_scope,r.export_data_scope,r.domain,e.department_path,
COALESCE(p.v2,'') AS policy_path,COALESCE(p.v3,'') AS policy_method FROM eligible e
JOIN bindings r ON r.domain IN (CAST(e.scope_domain AS BINARY),'*')
LEFT JOIN casbin_rule p ON p.ptype=CAST('p' AS BINARY) AND p.v0=r.code AND p.v1 IN (CAST(e.scope_domain AS BINARY),'*')
AND (?='' OR p.v3 IN (CAST(? AS BINARY),'*')) AND p.v4='' AND p.v5=''`
	if includeDirect {
		// 用户直授权能证明操作权，但没有角色数据范围，不能为受保护数据动作贡献范围。
		statement += ` UNION ALL SELECT e.scope_domain,0,CONCAT('user:',e.user_id),'','','','','',e.department_path,p.v2,p.v3 FROM eligible e
JOIN casbin_rule p ON p.ptype=CAST('p' AS BINARY) AND p.v0=CAST(CONCAT('user:',e.user_id) AS BINARY)
AND p.v1 IN (CAST(e.scope_domain AS BINARY),'*') AND p.v4='' AND p.v5=''`
	}
	var rows []UserRoleScope
	err = query(ctx, &rows, statement+" ORDER BY scope_domain,role_id,domain", userID, string(encoded), method, method)
	return rows, err
}

type UserScopeDescription struct {
	Roles  []UserRoleScope
	Scopes []string
	Count  int64
	Users  []UserScopeMember
}

type UserScopeMember struct {
	Id       int64  `db:"id"`
	Username string `db:"username"`
}

func (m *customSysUserModel) DescribeUserScope(ctx context.Context, actor UserActor) (UserScopeDescription, error) {
	actor = actor.forUserAction("read", "GET", "/v1/sys/user/list")
	var description UserScopeDescription
	err := m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		scope, rows, err := loadUserRoleScope(ctx, session.QueryRowsCtx, userDataScope{actor: actor})
		description.Roles = rows
		if errors.Is(err, ErrDataScopeDenied) {
			return nil
		}
		if err != nil {
			return err
		}
		description.Scopes = scope.labels()
		condition, args := scope.clause()
		where := " FROM sys_user WHERE deleted_at IS NULL AND " + condition
		if err := session.QueryRowCtx(ctx, &description.Count, "SELECT COUNT(*)"+where, args...); err != nil {
			return err
		}
		return session.QueryRowsCtx(ctx, &description.Users, "SELECT id,username"+where+" ORDER BY id DESC LIMIT 10", args...)
	})
	return description, err
}

func (s userDataScope) labels() []string {
	if s.all {
		return []string{"ALL"}
	}
	var labels []string
	if s.descendants {
		labels = append(labels, "DEPT_AND_CHILDREN")
	} else if s.department {
		labels = append(labels, "DEPT")
	}
	if s.self {
		labels = append(labels, "SELF")
	}
	return labels
}

func (s userDataScope) clause() (string, []any) {
	if s.all {
		return "1=1", nil
	}
	conditions, args := []string{}, []any{}
	if s.self {
		conditions, args = append(conditions, "id=?"), append(args, s.actor.UserId)
	}
	if s.department {
		// 保留未分配部门的 NULL/0 等价语义，普通部门可直接使用 idx_dept。
		if s.actor.DeptId == 0 {
			conditions = append(conditions, "dept_id IS NULL OR dept_id=0")
		} else {
			conditions, args = append(conditions, "dept_id=?"), append(args, s.actor.DeptId)
		}
	}
	if s.descendants {
		conditions = append(conditions, "dept_id IN (SELECT id FROM sys_dept WHERE deleted_at IS NULL AND status=1 AND path LIKE ?)")
		args = append(args, s.departmentPath+"%")
	}
	return "(" + strings.Join(conditions, " OR ") + ")", args
}

func (s userDataScope) check(ctx context.Context, query scopeQuery, userId, deptId int64) error {
	if s.all || s.self && userId > 0 && userId == s.actor.UserId || s.department && deptId == s.actor.DeptId {
		return nil
	}
	if s.descendants && deptId > 0 {
		var rows []struct {
			Id int64 `db:"id"`
		}
		if err := query(ctx, &rows, "SELECT id FROM sys_dept WHERE id=? AND deleted_at IS NULL AND status=1 AND path LIKE ?", deptId, s.departmentPath+"%"); err != nil {
			return err
		}
		if len(rows) == 1 {
			return nil
		}
	}
	return ErrDataScopeDenied
}

func (m *customSysUserModel) FindScopedUser(ctx context.Context, userId int64, actor UserActor) (*SysUser, error) {
	user, _, err := m.readScopedUser(ctx, userId, actor, false)
	return user, err
}

func (m *customSysUserModel) FindScopedUserDetail(ctx context.Context, userId int64, actor UserActor) (*SysUser, UserRoleSnapshot, error) {
	return m.readScopedUser(ctx, userId, actor, true)
}

func (m *customSysUserModel) readScopedUser(ctx context.Context, userId int64, actor UserActor, includeBindings bool) (*SysUser, UserRoleSnapshot, error) {
	actor = actor.forUserAction("read", "GET", UserOperationPath(userId, ""))
	var user SysUser
	var snapshot UserRoleSnapshot
	err := m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		scope, err := resolveUserScope(ctx, session.QueryRowsCtx, actor)
		if err != nil {
			return err
		}
		if err := session.QueryRowCtx(ctx, &user, "SELECT "+sysUserRows+" FROM sys_user WHERE id=? AND deleted_at IS NULL", userId); err != nil {
			return err
		}
		if err := scope.check(ctx, session.QueryRowsCtx, userId, user.DeptId.Int64); err != nil {
			return err
		}
		if includeBindings {
			snapshot, err = readUserRoleSnapshot(ctx, session, userId, user.DeptId.Int64, false)
		}
		return err
	})
	if err != nil {
		return nil, UserRoleSnapshot{}, err
	}
	return &user, snapshot, nil
}

// UserPatch 的指针保留更新字段存在性，不用零值推断是否更新。
type UserPatch struct {
	Nickname, RealName, Email, Phone, Remark *string
	DeptId, AvatarFileId                     *int64
	Gender, Status                           *int32
	UpdateRoles                              bool
	ExpectedRoleBindingsVersion              string
	RoleIds                                  []int64
	PrepareAvatar                            AvatarPrepare
	PrepareStatus                            func(context.Context, int64) error
	OwnAccount                               bool
}

type AvatarPrepare func(ctx context.Context, userId, oldFileId, newFileId int64) error

func validateUserPatch(p UserPatch) error {
	if p.DeptId != nil && *p.DeptId < 0 || p.AvatarFileId != nil && *p.AvatarFileId < 0 ||
		p.Gender != nil && (*p.Gender < 0 || *p.Gender > 2) ||
		p.Status != nil && *p.Status != 1 && *p.Status != 2 {
		return ErrInvalidMutation
	}
	for _, id := range p.RoleIds {
		if id <= 0 {
			return ErrInvalidMutation
		}
	}
	return nil
}

func isSuperAdmin(ctx context.Context, s sqlx.Session, userId int64) (bool, error) {
	var count struct {
		Total int64 `db:"total"`
	}
	err := s.QueryRowCtx(ctx, &count, "SELECT COUNT(*) AS total FROM casbin_rule g JOIN sys_role r ON r.code=g.v1 JOIN sys_user u ON g.v0=CONCAT('user:',u.id) WHERE g.ptype='g' AND g.v2='*' AND r.code='super_admin' AND r.status=1 AND r.deleted_at IS NULL AND u.status=1 AND u.deleted_at IS NULL AND u.id=?", userId)
	return count.Total > 0, err
}

func (m *customSysUserModel) IsSuperAdmin(ctx context.Context, userId int64) (bool, error) {
	var count struct {
		Total int64 `db:"total"`
	}
	err := m.QueryRowNoCacheCtx(ctx, &count, "SELECT COUNT(*) AS total FROM casbin_rule g JOIN sys_role r ON r.code=g.v1 JOIN sys_user u ON g.v0=CONCAT('user:',u.id) WHERE g.ptype='g' AND g.v2='*' AND r.code='super_admin' AND r.status=1 AND r.deleted_at IS NULL AND u.status=1 AND u.deleted_at IS NULL AND u.id=?", userId)
	return count.Total > 0, err
}

// 所有用户角色变更先锁同一内置角色行，串行检查最后一个管理员约束。
func lockSuperAdminRole(ctx context.Context, s sqlx.Session) error {
	var ids []struct {
		Id int64 `db:"id"`
	}
	return s.QueryRowsCtx(ctx, &ids, "SELECT id FROM sys_role WHERE code='super_admin' ORDER BY id FOR UPDATE")
}

func validateUserDepartment(ctx context.Context, s sqlx.Session, id int64) error {
	if id == 0 {
		return nil
	}
	var count struct {
		Total int64 `db:"total"`
	}
	if err := s.QueryRowCtx(ctx, &count, "SELECT COUNT(*) AS total FROM sys_dept WHERE id=? AND status=1 AND deleted_at IS NULL", id); err != nil {
		return err
	}
	if count.Total != 1 {
		return fmt.Errorf("%w: 部门不存在或已停用", ErrInvalidMutation)
	}
	return nil
}

func requireRoleAssignment(ctx context.Context, s sqlx.Session, actorId int64) error {
	allowed, err := isSuperAdmin(ctx, s, actorId)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrRoleAssignmentForbidden
	}
	return nil
}

// 在用户与策略版本锁内按主键顺序锁定角色，所有批次校验通过后再写入绑定。
func lockUserRoles(ctx context.Context, s sqlx.Session, ids []int64, existing map[string]bool) ([]string, error) {
	add := make([]string, 0, len(ids))
	for batch := range slices.Chunk(ids, policyBatchSize) {
		args := make([]any, len(batch))
		for i, id := range batch {
			args[i] = id
		}
		var roles []struct {
			Code   string `db:"code"`
			Status int64  `db:"status"`
		}
		query := "SELECT code,status FROM sys_role WHERE id IN (" + inPlaceholders(len(batch)) + ") AND deleted_at IS NULL ORDER BY id FOR UPDATE"
		if err := s.QueryRowsCtx(ctx, &roles, query, args...); err != nil {
			return nil, err
		}
		if len(roles) != len(batch) {
			return nil, fmt.Errorf("%w: 角色不存在", ErrInvalidMutation)
		}
		for _, role := range roles {
			if existing[role.Code] {
				// 保留停用角色及其所有部门域，剩余的旧绑定才需要移除。
				delete(existing, role.Code)
				continue
			}
			if role.Status != 1 {
				return nil, fmt.Errorf("%w: 角色已停用", ErrInvalidMutation)
			}
			add = append(add, role.Code)
		}
	}
	return add, nil
}

// 调用方已锁定用户和策略版本。只迁移保留角色的原主部门域，增删和迁移结束后统一重建策略。
func updateUserRoles(ctx context.Context, s sqlx.Session, user *SysUser, deptId int64, patch UserPatch) error {
	subject := fmt.Sprintf("user:%d", user.Id)
	var existing []struct {
		Code sql.NullString `db:"code"`
	}
	// 历史绑定按数据库排序规则匹配标准编码，保留无匹配结果以拒绝孤立绑定。
	if err := s.QueryRowsCtx(ctx, &existing, `SELECT DISTINCT r.code
FROM casbin_rule g LEFT JOIN sys_role r ON r.code=g.v1 AND r.deleted_at IS NULL
WHERE g.ptype='g' AND g.v0=?`, subject); err != nil {
		return err
	}
	codes := make([]string, 0, len(existing))
	for _, row := range existing {
		if row.Code.Valid {
			codes = append(codes, row.Code.String)
		}
	}
	var add, removed []string
	if patch.UpdateRoles {
		ids := slices.Clone(patch.RoleIds)
		slices.Sort(ids)
		ids = slices.Compact(ids)
		if len(ids) > 0 && ids[0] <= 0 {
			return ErrInvalidMutation
		}
		old := make(map[string]bool, len(codes))
		for _, code := range codes {
			old[code] = true
		}
		var err error
		add, err = lockUserRoles(ctx, s, ids, old)
		if err != nil {
			return err
		}
		removed = slices.Sorted(maps.Keys(old))
	}
	// 请求角色无效时优先报告参数错误，再检查失配的历史绑定。
	if len(codes) != len(existing) {
		return sqlx.ErrNotFound
	}
	if err := writeUserRoleBindings(ctx, s, subject, deptId, add, removed); err != nil {
		return err
	}
	if deptId != user.DeptId.Int64 && len(codes) > len(removed) {
		oldDomain, newDomain := fmt.Sprintf("dept:%d", user.DeptId.Int64), fmt.Sprintf("dept:%d", deptId)
		if _, err := s.ExecCtx(ctx, "INSERT IGNORE INTO casbin_rule (ptype,v0,v1,v2,v3,v4,v5) SELECT ptype,v0,v1,?,v3,v4,v5 FROM casbin_rule WHERE ptype='g' AND v0=? AND v2=?", newDomain, subject, oldDomain); err != nil {
			return err
		}
		if _, err := s.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE ptype='g' AND v0=? AND v2=?", subject, oldDomain); err != nil {
			return err
		}
	}
	// 旧角色已从角色表取得标准编码，新角色已加锁核验，保留的角色也要修复历史策略。
	return writeRolePolicies(ctx, s, append(codes, add...))
}

func writeUserRoleBindings(ctx context.Context, s sqlx.Session, subject string, deptId int64, add, removed []string) error {
	deptDomain := fmt.Sprintf("dept:%d", deptId)
	for batch := range slices.Chunk(add, policyBatchSize) {
		args := make([]any, 0, 3*len(batch))
		for _, code := range batch {
			domain := deptDomain
			if code == "super_admin" {
				domain = "*"
			}
			args = append(args, subject, code, domain)
		}
		values := strings.TrimSuffix(strings.Repeat("('g',?,?,?),", len(batch)), ",")
		if _, err := s.ExecCtx(ctx, "INSERT INTO casbin_rule (ptype,v0,v1,v2) VALUES "+values, args...); err != nil {
			return err
		}
	}
	for batch := range slices.Chunk(removed, policyBatchSize) {
		args := []any{subject}
		for _, code := range batch {
			args = append(args, code)
		}
		query := "DELETE FROM casbin_rule WHERE ptype='g' AND v0=? AND v1 IN (" + inPlaceholders(len(batch)) + ")"
		if _, err := s.ExecCtx(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

func preserveLastSuperAdmin(ctx context.Context, s sqlx.Session, userId int64, wasSuper bool, status int64) error {
	if !wasSuper {
		return nil
	}
	stillSuper, err := isSuperAdmin(ctx, s, userId)
	if err != nil {
		return err
	}
	if stillSuper && status == 1 {
		return nil
	}
	var count struct {
		Total int64 `db:"total"`
	}
	err = s.QueryRowCtx(ctx, &count, "SELECT COUNT(DISTINCT u.id) AS total FROM casbin_rule g JOIN sys_role r ON r.code=g.v1 JOIN sys_user u ON g.v0=CONCAT('user:',u.id) WHERE g.ptype='g' AND g.v2='*' AND r.code='super_admin' AND r.status=1 AND r.deleted_at IS NULL AND u.status=1 AND u.deleted_at IS NULL AND u.id<>?", userId)
	if err != nil {
		return err
	}
	if count.Total == 0 {
		return ErrLastSuperAdmin
	}
	return nil
}

func (m *customSysUserModel) CreateWithRoles(ctx context.Context, user *SysUser, actor UserActor, roleIds []int64) error {
	actor = actor.forUserAction("write", "POST", "/v1/sys/user/create")
	status, gender := int32(user.Status), int32(user.Gender)
	deptId, avatarId := user.DeptId.Int64, user.AvatarFileId.Int64
	if avatarId != 0 {
		return fmt.Errorf("%w: 请先创建用户，再编辑头像", ErrInvalidMutation)
	}
	if err := validateUserPatch(UserPatch{Status: &status, Gender: &gender, DeptId: &deptId, AvatarFileId: &avatarId, RoleIds: roleIds}); err != nil {
		return err
	}
	err := m.TransactCtx(ctx, withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		if _, err := lockActiveDepartments(ctx, s); err != nil {
			return err
		}
		if err := lockSuperAdminRole(ctx, s); err != nil {
			return err
		}
		if err := validateUserDepartment(ctx, s, deptId); err != nil {
			return err
		}
		scope, err := resolveUserScope(ctx, s.QueryRowsCtx, actor)
		if err != nil {
			return err
		}
		if err := scope.check(ctx, s.QueryRowsCtx, 0, deptId); err != nil {
			return err
		}
		var existing struct {
			Id uint64 `db:"id"`
		}
		err = s.QueryRowCtx(ctx, &existing, "SELECT id FROM sys_user WHERE username=? FOR UPDATE", user.Username)
		if err == nil {
			return ErrUsernameExists
		}
		if !errors.Is(err, sqlx.ErrNotFound) {
			return err
		}
		if err = insertUser(ctx, s, user); err != nil {
			return err
		}
		if len(roleIds) > 0 {
			if err := requireRoleAssignment(ctx, s, actor.UserId); err != nil {
				return err
			}
			return updateUserRoles(ctx, s, user, deptId, UserPatch{UpdateRoles: true, RoleIds: roleIds})
		}
		return nil
	}))
	if err != nil {
		return err
	}
	return committedCacheError(m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, user.Id), cacheGozeroAdminSysUserUsernamePrefix+user.Username))
}

func insertUser(ctx context.Context, session sqlx.Session, user *SysUser) error {
	result, err := session.ExecCtx(ctx, "INSERT INTO sys_user (username,password_hash,nickname,real_name,email,phone,dept_id,avatar_file_id,gender,status,remark) VALUES (?,?,?,?,?,?,?,?,?,?,?)", user.Username, user.PasswordHash, user.Nickname, user.RealName, user.Email, user.Phone, user.DeptId, user.AvatarFileId, user.Gender, user.Status, user.Remark)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return ErrUsernameExists
		}
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	user.Id = uint64(id)
	return nil
}

func (m *customSysUserModel) UpdatePartial(ctx context.Context, userId int64, actor UserActor, p UserPatch) error {
	actor = actor.forUserAction("write", "PUT", UserOperationPath(userId, ""))
	if userId <= 0 || actor.UserId <= 0 {
		return ErrInvalidMutation
	}
	if err := validateUserPatch(p); err != nil {
		return err
	}
	var username string
	err := m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		if p.UpdateRoles || p.DeptId != nil || p.Status != nil {
			if err := bumpPolicyRevision(ctx, s); err != nil {
				return err
			}
		}
		if _, err := lockActiveDepartments(ctx, s); err != nil {
			return err
		}
		if err := lockSuperAdminRole(ctx, s); err != nil {
			return err
		}
		var user SysUser
		if err := s.QueryRowCtx(ctx, &user, "SELECT "+sysUserRows+" FROM sys_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", userId); err != nil {
			return err
		}
		scope, err := resolveUserScope(ctx, s.QueryRowsCtx, actor)
		if err != nil {
			return err
		}
		if err := scope.check(ctx, s.QueryRowsCtx, userId, user.DeptId.Int64); err != nil {
			return err
		}
		username = user.Username
		wasSuper, err := isSuperAdmin(ctx, s, userId)
		if err != nil {
			return err
		}
		deptId := user.DeptId.Int64
		if p.DeptId != nil {
			deptId = *p.DeptId
		}
		if p.UpdateRoles || deptId != user.DeptId.Int64 {
			if err := requireRoleAssignment(ctx, s, actor.UserId); err != nil {
				return err
			}
			if err := checkUserRoleSnapshot(ctx, s, userId, user.DeptId.Int64, p.ExpectedRoleBindingsVersion); err != nil {
				return err
			}
		}
		if p.UpdateRoles || p.DeptId != nil {
			if err := validateUserDepartment(ctx, s, deptId); err != nil {
				return err
			}
		}
		if p.UpdateRoles || deptId != user.DeptId.Int64 {
			if err := updateUserRoles(ctx, s, &user, deptId, p); err != nil {
				return err
			}
		}
		status := user.Status
		if p.Status != nil {
			status = int64(*p.Status)
		}
		if err := preserveLastSuperAdmin(ctx, s, userId, wasSuper, status); err != nil {
			return err
		}
		// 重新启用前也撤销旧会话，避免停用期间保持离线的令牌恢复有效。
		if status != user.Status && p.PrepareStatus != nil {
			if err := p.PrepareStatus(ctx, userId); err != nil {
				return err
			}
		}
		sets, args := make([]string, 0, 10), make([]any, 0, 11)
		add := func(column string, value any) { sets = append(sets, column+"=?"); args = append(args, value) }
		if p.Nickname != nil {
			add("nickname", *p.Nickname)
		}
		if p.RealName != nil {
			add("real_name", *p.RealName)
		}
		if p.Email != nil {
			add("email", *p.Email)
		}
		if p.Phone != nil {
			add("phone", *p.Phone)
		}
		if p.Remark != nil {
			add("remark", *p.Remark)
		}
		if p.Gender != nil {
			add("gender", *p.Gender)
		}
		if p.Status != nil {
			add("status", *p.Status)
		}
		if p.DeptId != nil {
			add("dept_id", sql.NullInt64{Int64: deptId, Valid: deptId > 0})
		}
		if p.AvatarFileId != nil {
			if p.PrepareAvatar != nil {
				if err := p.PrepareAvatar(ctx, userId, user.AvatarFileId.Int64, *p.AvatarFileId); err != nil {
					return err
				}
			}
			add("avatar_file_id", sql.NullInt64{Int64: *p.AvatarFileId, Valid: *p.AvatarFileId > 0})
		}
		if len(sets) > 0 {
			args = append(args, userId)
			if _, err = s.ExecCtx(ctx, "UPDATE sys_user SET "+strings.Join(sets, ",")+" WHERE id=? AND deleted_at IS NULL", args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return committedCacheError(m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, userId), cacheGozeroAdminSysUserUsernamePrefix+username))
}

// 事务结束后再按用户当前真实头像对账，防止较早请求误删较晚请求正在使用的引用。
func (m *customSysUserModel) ReconcileAvatar(ctx context.Context, userId int64, reconcile func(context.Context, int64) error) error {
	return m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var row struct {
			AvatarFileId int64        `db:"avatar_file_id"`
			DeletedAt    sql.NullTime `db:"deleted_at"`
		}
		err := s.QueryRowCtx(ctx, &row, "SELECT COALESCE(avatar_file_id,0) AS avatar_file_id,deleted_at FROM sys_user WHERE id=? FOR UPDATE", userId)
		if err != nil && !errors.Is(err, sqlx.ErrNotFound) {
			return err
		}
		keep := row.AvatarFileId
		if errors.Is(err, sqlx.ErrNotFound) || row.DeletedAt.Valid {
			keep = 0
		}
		return reconcile(ctx, keep)
	})
}

func (m *customSysUserModel) ListUserRoleIds(ctx context.Context, userIds []int64) (map[int64][]int64, error) {
	result := make(map[int64][]int64, len(userIds))
	if len(userIds) == 0 {
		return result, nil
	}
	args := make([]any, 0, len(userIds))
	for _, id := range userIds {
		args = append(args, fmt.Sprintf("user:%d", id))
		result[id] = []int64{}
	}
	var rows []struct {
		UserId int64 `db:"user_id"`
		RoleId int64 `db:"role_id"`
	}
	err := m.QueryRowsNoCacheCtx(ctx, &rows, "SELECT DISTINCT CAST(SUBSTRING(g.v0,6) AS UNSIGNED) AS user_id,r.id AS role_id FROM casbin_rule g JOIN sys_role r ON r.code=g.v1 WHERE g.ptype='g' AND g.v0 IN ("+inPlaceholders(len(args))+") AND r.deleted_at IS NULL ORDER BY user_id,role_id", args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		result[r.UserId] = append(result[r.UserId], r.RoleId)
	}
	return result, nil
}

// 持有目标用户行锁时检查。先核对数据范围，避免向无权访问的调用者透露头像状态。
func (scope userDataScope) checkDelete(ctx context.Context, query scopeQuery, user *SysUser, canReleaseAvatar bool) error {
	if err := scope.check(ctx, query, int64(user.Id), user.DeptId.Int64); err != nil {
		return err
	}
	if user.DeletedAt.Valid {
		return sqlx.ErrNotFound
	}
	if !canReleaseAvatar && user.AvatarFileId.Valid && user.AvatarFileId.Int64 > 0 {
		return ErrAvatarReleaseUnavailable
	}
	return nil
}

func (m *customSysUserModel) DeleteWithRoles(ctx context.Context, userId int64, actor UserActor, canReleaseAvatar bool) error {
	actor = actor.forUserAction("write", "DELETE", UserOperationPath(userId, ""))
	if userId <= 0 {
		return ErrInvalidMutation
	}
	var username string
	err := m.TransactCtx(ctx, withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		if _, err := lockActiveDepartments(ctx, s); err != nil {
			return err
		}
		if err := lockSuperAdminRole(ctx, s); err != nil {
			return err
		}
		var user SysUser
		if err := s.QueryRowCtx(ctx, &user, "SELECT "+sysUserRows+" FROM sys_user WHERE id=? FOR UPDATE", userId); err != nil {
			return err
		}
		scope, err := resolveUserScope(ctx, s.QueryRowsCtx, actor)
		if err != nil {
			return err
		}
		if err := scope.checkDelete(ctx, s.QueryRowsCtx, &user, canReleaseAvatar); err != nil {
			return err
		}
		username = user.Username
		wasSuper, err := isSuperAdmin(ctx, s, userId)
		if err != nil {
			return err
		}
		if err := preserveLastSuperAdmin(ctx, s, userId, wasSuper, 2); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "UPDATE sys_user SET deleted_at=NOW() WHERE id=? AND deleted_at IS NULL", userId); err != nil {
			return err
		}
		_, err = s.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE ptype='g' AND v0=?", fmt.Sprintf("user:%d", userId))
		return err
	}))
	if err != nil {
		return err
	}
	return committedCacheError(m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, userId), cacheGozeroAdminSysUserUsernamePrefix+username))
}

// UserListFilter 用户列表筛选（空值/0 不过滤）
type UserListFilter struct {
	Actor    UserActor
	Username string
	Nickname string
	DeptId   int64
	Status   int64
}

// 密码变更只写密码列；锁内检查避免旧用户快照恢复已删除用户或覆盖头像引用。
// expectedHash 为空表示管理员重置，否则用于自助改密的并发校验。
func (m *customSysUserModel) UpdatePassword(ctx context.Context, userId uint64, actor UserActor, expectedHash, newHash string, revoke func(context.Context, int64) error) error {
	actor = actor.forUserAction("write", "POST", UserOperationPath(int64(userId), "/password"))
	if userId == 0 || newHash == "" {
		return ErrInvalidMutation
	}
	if actor.OwnAccount && (actor.UserId != int64(userId) || expectedHash == "") {
		return ErrDataScopeDenied
	}
	var username string
	err := m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		// 与角色分配保持一致的锁顺序，避免重置密码期间操作者或目标的特权绑定发生变化。
		if !actor.OwnAccount {
			if err := lockSuperAdminRole(ctx, s); err != nil {
				return err
			}
		}
		var user struct {
			Username     string `db:"username"`
			PasswordHash string `db:"password_hash"`
			Status       int64  `db:"status"`
			DeptId       int64  `db:"dept_id"`
		}
		if err := s.QueryRowCtx(ctx, &user, "SELECT username,password_hash,status,COALESCE(dept_id,0) AS dept_id FROM sys_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", userId); err != nil {
			return err
		}
		scope, err := resolveUserScope(ctx, s.QueryRowsCtx, actor)
		if err != nil {
			return err
		}
		if err := scope.check(ctx, s.QueryRowsCtx, int64(userId), user.DeptId); err != nil {
			return err
		}
		if user.Status != 1 {
			return ErrUserDisabled
		}
		if !actor.OwnAccount {
			protected, err := isSuperAdmin(ctx, s, int64(userId))
			if err != nil {
				return err
			}
			if protected {
				allowed, err := isSuperAdmin(ctx, s, actor.UserId)
				if err != nil {
					return err
				}
				if !allowed {
					return ErrDataScopeDenied
				}
			}
		}
		if expectedHash != "" && user.PasswordHash != expectedHash {
			return ErrPasswordChanged
		}
		// 与登录签发使用同一行锁；先撤销再提交，避免旧密码登录跨过撤销窗口。
		if err := revoke(ctx, int64(userId)); err != nil {
			return err
		}
		username = user.Username
		_, err = s.ExecCtx(ctx, "UPDATE sys_user SET password_hash=?,failed_login_count=0,locked_until=NULL,updated_at=NOW() WHERE id=? AND deleted_at IS NULL AND status=1", newHash, userId)
		return err
	})
	if err != nil {
		return err
	}
	return m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, userId), cacheGozeroAdminSysUserUsernamePrefix+username)
}

// 密码校验可在锁外执行，但签发会话前必须锁行核对快照，和改密、停用串行。
func (m *customSysUserModel) WithLoginUser(ctx context.Context, userId uint64, expectedHash string, issue func(context.Context, *SysUser) error) error {
	var username string
	err := m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var user SysUser
		if err := s.QueryRowCtx(ctx, &user, "SELECT "+sysUserRows+" FROM sys_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", userId); err != nil {
			return err
		}
		if user.Status != 1 {
			return ErrUserDisabled
		}
		if user.PasswordHash != expectedHash {
			return ErrPasswordChanged
		}
		if user.LockedUntil.Valid && user.LockedUntil.Time.After(time.Now()) {
			return ErrAccountLocked
		}
		if _, err := s.ExecCtx(ctx, "UPDATE sys_user SET failed_login_count=0,locked_until=NULL WHERE id=? AND deleted_at IS NULL", userId); err != nil {
			return err
		}
		username = user.Username
		return issue(ctx, &user)
	})
	if err != nil {
		return err
	}
	_ = m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, userId), cacheGozeroAdminSysUserUsernamePrefix+username)
	return nil
}

// 会话、账号和头像状态需要最新值，软删状态交给调用方判断。
func (m *customSysUserModel) FindCurrent(ctx context.Context, id uint64) (*SysUser, error) {
	var user SysUser
	if err := m.QueryRowNoCacheCtx(ctx, &user, "SELECT "+sysUserRows+" FROM sys_user WHERE id=?", id); err != nil {
		return nil, err
	}
	return &user, nil
}

// 登录读取必须绕过缓存，避免锁定计数或解锁后的旧快照影响认证。
func (m *customSysUserModel) FindOneByUsernameForLogin(ctx context.Context, username string) (*SysUser, error) {
	var user SysUser
	err := m.QueryRowNoCacheCtx(ctx, &user, "SELECT "+sysUserRows+" FROM sys_user WHERE username=? LIMIT 1", username)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// RecordLoginFailure 在行锁内累计失败并设置临时锁定；过期锁定会先按新一轮失败重新计数。
func (m *customSysUserModel) RecordLoginFailure(ctx context.Context, userId uint64, maxFailures int, lockSeconds int64) (bool, int64, error) {
	if userId == 0 || maxFailures <= 0 || lockSeconds <= 0 {
		return false, 0, ErrInvalidMutation
	}
	locked, lockedUntil := false, int64(0)
	var username string
	err := m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var user struct {
			Username         string       `db:"username"`
			FailedLoginCount uint64       `db:"failed_login_count"`
			LockedUntil      sql.NullTime `db:"locked_until"`
			Status           int64        `db:"status"`
		}
		if err := s.QueryRowCtx(ctx, &user, "SELECT username,failed_login_count,locked_until,status FROM sys_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", userId); err != nil {
			return err
		}
		if user.Status != 1 {
			return ErrUserDisabled
		}
		username = user.Username
		if user.LockedUntil.Valid && user.LockedUntil.Time.After(time.Now()) {
			locked, lockedUntil = true, user.LockedUntil.Time.Unix()
			return nil
		}
		count := user.FailedLoginCount + 1
		if user.LockedUntil.Valid {
			count = 1
		}
		if count >= uint64(maxFailures) {
			locked, lockedUntil = true, time.Now().Add(time.Duration(lockSeconds)*time.Second).Unix()
			_, err := s.ExecCtx(ctx, "UPDATE sys_user SET failed_login_count=?,locked_until=FROM_UNIXTIME(?),updated_at=NOW() WHERE id=? AND deleted_at IS NULL", count, lockedUntil, userId)
			return err
		}
		_, err := s.ExecCtx(ctx, "UPDATE sys_user SET failed_login_count=?,locked_until=NULL,updated_at=NOW() WHERE id=? AND deleted_at IS NULL", count, userId)
		return err
	})
	if err != nil {
		return false, 0, err
	}
	_ = m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, userId), cacheGozeroAdminSysUserUsernamePrefix+username)
	return locked, lockedUntil, nil
}

// UnlockLogin 仅清除登录锁定和失败计数，不改变账号启停状态或现有会话。
func (m *customSysUserModel) UnlockLogin(ctx context.Context, userId int64, actor UserActor) error {
	actor = actor.forUserAction("write", "POST", UserOperationPath(userId, "/security/unlock"))
	if userId <= 0 || actor.UserId <= 0 {
		return ErrInvalidMutation
	}
	var username string
	err := m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var user struct {
			Username string `db:"username"`
			DeptId   int64  `db:"dept_id"`
			Status   int64  `db:"status"`
		}
		if err := s.QueryRowCtx(ctx, &user, "SELECT username,COALESCE(dept_id,0) AS dept_id,status FROM sys_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", userId); err != nil {
			return err
		}
		if user.Status != 1 {
			return ErrUserDisabled
		}
		scope, err := resolveUserScope(ctx, s.QueryRowsCtx, actor)
		if err != nil {
			return err
		}
		if err := scope.check(ctx, s.QueryRowsCtx, userId, user.DeptId); err != nil {
			return err
		}
		username = user.Username
		_, err = s.ExecCtx(ctx, "UPDATE sys_user SET failed_login_count=0,locked_until=NULL,updated_at=NOW() WHERE id=? AND deleted_at IS NULL", userId)
		return err
	})
	if err != nil {
		return err
	}
	return m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, userId), cacheGozeroAdminSysUserUsernamePrefix+username)
}

// UpdateLastLogin 只更新登录字段，避免并发软删除后旧用户快照整行回写导致复活。
func (m *customSysUserModel) UpdateLastLogin(ctx context.Context, userId uint64, ip string) error {
	user, err := m.FindOne(ctx, userId)
	if err != nil {
		return err
	}
	idKey := fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, userId)
	usernameKey := cacheGozeroAdminSysUserUsernamePrefix + user.Username
	_, err = m.ExecCtx(ctx, func(ctx context.Context, conn sqlx.SqlConn) (sql.Result, error) {
		return conn.ExecCtx(ctx, "UPDATE sys_user SET last_login_at=?,last_login_ip=? WHERE id=? AND deleted_at IS NULL AND status=1", time.Now(), ip, userId)
	}, idKey, usernameKey)
	return err
}

// UserRow 用户列表行（可空列 COALESCE、时间列 UNIX_TIMESTAMP，均带 AS 别名防静默零值）
type UserRow struct {
	Id               int64  `db:"id"`
	Username         string `db:"username"`
	Nickname         string `db:"nickname"`
	RealName         string `db:"real_name"`
	Email            string `db:"email"`
	Phone            string `db:"phone"`
	DeptId           int64  `db:"dept_id"`
	AvatarFileId     int64  `db:"avatar_file_id"`
	Gender           int32  `db:"gender"`
	Status           int32  `db:"status"`
	Remark           string `db:"remark"`
	LastLoginAt      int64  `db:"last_login_at"`
	LastLoginIp      string `db:"last_login_ip"`
	FailedLoginCount uint64 `db:"failed_login_count"`
	LockedUntil      int64  `db:"locked_until"`
	CreatedAt        int64  `db:"created_at"`
	UpdatedAt        int64  `db:"updated_at"`
}

// NewSysUserModel returns a model for the database table.
func NewSysUserModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) SysUserModel {
	return &customSysUserModel{
		defaultSysUserModel: &defaultSysUserModel{
			CachedConn: newTransitionConn(conn, c, opts...),
			table:      "`sys_user`",
		},
	}
}

const allUsersWhere = "deleted_at IS NULL"

func userListWhere(ctx context.Context, query scopeQuery, f UserListFilter) (string, []any, error) {
	f.Actor = f.Actor.forUserAction("read", "GET", "/v1/sys/user/list")
	scope, err := resolveUserScope(ctx, query, f.Actor)
	if err != nil {
		return "", nil, err
	}
	where := allUsersWhere
	var args []any
	if !scope.all {
		condition, values := scope.clause()
		where += " AND " + condition
		args = values
	}
	if f.Username != "" {
		where += " AND username LIKE ?"
		args = append(args, "%"+f.Username+"%")
	}
	if f.Nickname != "" {
		where += " AND nickname LIKE ?"
		args = append(args, "%"+f.Nickname+"%")
	}
	if f.DeptId > 0 {
		where += " AND dept_id=?"
		args = append(args, f.DeptId)
	}
	if f.Status > 0 {
		where += " AND status=?"
		args = append(args, f.Status)
	}
	return where, args, nil
}

func (m *customSysUserModel) ListUserPage(ctx context.Context, f UserListFilter, page, pageSize int64) ([]*UserRow, int64, error) {
	where, args, err := userListWhere(ctx, m.QueryRowsNoCacheCtx, f)
	if err != nil {
		return nil, 0, err
	}
	const columns = "id, username, nickname, real_name, email, phone, COALESCE(dept_id,0) AS dept_id, COALESCE(avatar_file_id,0) AS avatar_file_id, " +
		"gender, status, remark, COALESCE(UNIX_TIMESTAMP(last_login_at),0) AS last_login_at, last_login_ip, failed_login_count, COALESCE(UNIX_TIMESTAMP(locked_until),0) AS locked_until, " +
		"UNIX_TIMESTAMP(created_at) AS created_at, UNIX_TIMESTAMP(updated_at) AS updated_at"
	// 只合并本实例已授权的全量计数。未分配部门等范围同样可能没有 SQL 参数。
	var counts *countGroup
	if where == allUsersWhere {
		counts = &m.allUserCount
	}
	return listPageByID[UserRow](ctx, m.CachedConn, columns, " FROM sys_user WHERE "+where, args, page, pageSize, counts)
}
