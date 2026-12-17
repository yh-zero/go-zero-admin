package model

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/casbinauth"
)

// UserScopeAction 在可信服务端选择数据范围，并按实际接口筛选贡献该范围的角色。
type UserScopeAction struct {
	Kind, Method, Path string
}

func (a UserActor) WithAction(kind, method, path string) UserActor {
	a.Action = UserScopeAction{kind, method, path}
	return a
}

func (a UserActor) forUserAction(kind, method, path string) UserActor {
	if a.Action.Kind == "" {
		return a.WithAction(kind, method, path)
	}
	return a
}

func UserOperationPath(id int64, suffix string) string {
	return fmt.Sprintf("/v1/sys/user/%d%s", id, suffix)
}

func CheckUserExportScope(ctx context.Context, query scopeQuery, actor UserActor) error {
	_, err := resolveUserScope(ctx, query, actor.WithAction("export", "POST", "/v1/sys/export/tasks"))
	return err
}

var scopedUserOperations = [...]UserScopeAction{
	{"read", "GET", "/v1/sys/user/list"}, {"read", "GET", "/v1/sys/user/:id"}, {"read", "GET", "/v1/sys/user/:id/security-events"},
	{"write", "PUT", "/v1/sys/user/:id"}, {"write", "DELETE", "/v1/sys/user/:id"},
	{"write", "POST", "/v1/sys/user/create"}, {"write", "POST", "/v1/sys/user/import"},
	{"write", "POST", "/v1/sys/user/:id/password"}, {"write", "POST", "/v1/sys/user/:id/security/revoke-sessions"},
	{"write", "POST", "/v1/sys/user/:id/security/unlock"}, {"write", "POST", "/v1/sys/dept/create"}, {"write", "PUT", "/v1/sys/dept/:id"},
	{"export", "POST", "/v1/sys/export/tasks"},
}

type delegationRoute struct {
	Method string `db:"method"`
	Path   string `db:"path"`
}

// Casbin keyMatch2 同时支持正则；只有普通静态段、完整参数段、末尾 /* 可以做包含关系证明。
var delegationParameter = regexp.MustCompile(`^:[A-Za-z_][A-Za-z_0-9]*$`)

func simpleDelegationPath(path string) bool {
	if path == "/" {
		return true
	}
	if !strings.HasPrefix(path, "/") || strings.IndexFunc(path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return false
	}
	parts := strings.Split(path[1:], "/")
	for i, part := range parts {
		if part == "*" && i == len(parts)-1 || delegationParameter.MatchString(part) {
			continue
		}
		if part == "" || strings.ContainsAny(part, `:.+*?[]{}()|^$\`) {
			return false
		}
	}
	return true
}

// commonDelegationPath 返回两个标准路由模式交集的路径，保留具体 ID，以便复用相应角色的动作范围。
func commonDelegationPath(left, right string) (string, bool) {
	if !simpleDelegationPath(left) || !simpleDelegationPath(right) {
		return "", false
	}
	a, b := strings.Split(left, "/"), strings.Split(right, "/")
	out := make([]string, 0, len(a))
	for i := 0; i < len(a) && i < len(b); i++ {
		x, y := a[i], b[i]
		switch {
		case x == "*":
			return strings.Join(append(out, b[i:]...), "/"), true
		case y == "*":
			return strings.Join(append(out, a[i:]...), "/"), true
		case x == y, strings.HasPrefix(y, ":") && x != "":
			out = append(out, x)
		case strings.HasPrefix(x, ":") && y != "":
			out = append(out, y)
		default:
			return "", false
		}
	}
	return strings.Join(out, "/"), len(a) == len(b)
}

func policyCoversRoute(policy UserRoleScope, target delegationRoute) bool {
	if policy.PolicyMethod != "*" && policy.PolicyMethod != target.Method {
		return false
	}
	if !strings.ContainsAny(target.Path, ":*") {
		return casbinauth.MatchPolicyPath(target.Path, policy.PolicyPath)
	}
	// 目标含参数时按集合包含判断，不能把模板文本直接当作实际请求。
	intersection, ok := commonDelegationPath(target.Path, policy.PolicyPath)
	return ok && intersection == target.Path
}

func delegationActions(routes []delegationRoute) (map[UserScopeAction]bool, error) {
	actions := make(map[UserScopeAction]bool)
	for _, route := range routes {
		if !simpleDelegationPath(route.Path) {
			return nil, ErrDataScopeDenied
		}
		for _, action := range scopedUserOperations {
			if route.Method != "*" && route.Method != action.Method {
				continue
			}
			path, ok := commonDelegationPath(action.Path, route.Path)
			if !ok {
				continue
			}
			// 这里的 :id 只表示数字 ID。具名静态路由拥有独立处理器。
			if strings.Contains(action.Path, "/:id") {
				part := strings.Split(path, "/")[4]
				if !strings.HasPrefix(part, ":") {
					id, err := strconv.ParseUint(part, 10, 63)
					if err != nil || id == 0 {
						continue
					}
				}
			}
			action.Path = path
			actions[action] = true
		}
	}
	return actions, nil
}

type roleGrant struct {
	Method string `db:"method"`
	Path   string `db:"path"`
	Domain string `db:"domain"`
}

func roleDelegationAdmin(ctx context.Context, session sqlx.Session, actor UserActor) (bool, error) {
	if actor.UserId <= 0 || actor.DeptId < 0 {
		return false, ErrDataScopeDenied
	}
	return isSuperAdmin(ctx, session, actor.UserId)
}

// 在角色写事务的同一策略版本内核验。成员域和策略域各自限制实际授权，ALL 只描述数据行范围。
func checkRoleScopeDelegation(ctx context.Context, session sqlx.Session, role *SysRole, actor UserActor) error {
	admin, err := roleDelegationAdmin(ctx, session, actor)
	if err != nil || admin {
		return err
	}
	return checkNonAdminRoleDelegation(ctx, session, role, actor)
}

func checkNonAdminRoleDelegation(ctx context.Context, session sqlx.Session, role *SysRole, actor UserActor) error {
	if role.Code == "super_admin" {
		return ErrDataScopeDenied
	}
	var grants []roleGrant
	if err := session.QueryRowsCtx(ctx, &grants, `SELECT DISTINCT a.method,a.path,'*' AS domain FROM sys_role_menu rm
JOIN sys_permission sp ON sp.menu_id=rm.menu_id JOIN sys_api a ON a.id=sp.api_id WHERE rm.role_id=?
UNION SELECT CAST(p.v3 AS BINARY),CAST(p.v2 AS BINARY),CAST(p.v1 AS BINARY) FROM casbin_rule p WHERE p.ptype=CAST('p' AS BINARY) AND p.v0=?`, role.Id, role.Code); err != nil {
		return err
	}
	var bindings []scopeBinding
	if err := session.QueryRowsCtx(ctx, &bindings, `SELECT DISTINCT g.v2 AS domain,COALESCE(d.path,'') AS domain_path,
COALESCE(u.dept_id,0) AS user_dept,COALESCE(ud.path,'') AS user_path,(u.id=?) AS own_user
FROM casbin_rule g JOIN sys_user u ON g.v0=CONCAT('user:',u.id) AND u.deleted_at IS NULL
LEFT JOIN sys_dept d ON g.v2=CONCAT('dept:',d.id) AND d.status=1 AND d.deleted_at IS NULL
LEFT JOIN sys_dept ud ON ud.id=u.dept_id AND ud.status=1 AND ud.deleted_at IS NULL
WHERE g.ptype='g' AND g.v1=?`, actor.UserId, role.Code); err != nil {
		return err
	}
	current := fmt.Sprintf("dept:%d", actor.DeptId)
	recipients := map[string][]scopeBinding{current: nil}
	for _, binding := range bindings {
		if binding.OwnUser {
			return ErrDataScopeDenied
		}
		recipients[binding.Domain] = append(recipients[binding.Domain], binding)
	}
	domains := make([]string, 0, len(recipients))
	for domain := range recipients {
		domains = append(domains, domain)
	}
	slices.Sort(domains)
	policies, err := queryScopePolicies(ctx, session.QueryRowsCtx, actor.UserId, "", domains, true)
	if err != nil {
		return err
	}
	byDomain := make(map[string][]UserRoleScope, len(domains))
	for _, policy := range policies {
		byDomain[policy.ScopeDomain] = append(byDomain[policy.ScopeDomain], policy)
	}
	if len(byDomain[current]) == 0 {
		return ErrDataScopeDenied
	}
	for _, grant := range grants {
		route := delegationRoute{grant.Method, grant.Path}
		actions, err := delegationActions([]delegationRoute{route})
		if err != nil {
			return err
		}
		// 当前上下文界定操作者可委派的数据，受影响域额外证明该域的操作及范围。
		if !canDelegateRoute(actor, role, route, actions, byDomain[current], affectedBindings(bindings, grant.Domain)) {
			return ErrDataScopeDenied
		}
		for domain, targets := range recipients {
			if domain == current || grant.Domain != "*" && domain != "*" && domain != grant.Domain {
				continue
			}
			local := actor
			if domain != "*" {
				number, ok := strings.CutPrefix(domain, "dept:")
				id, err := strconv.ParseInt(number, 10, 64)
				if !ok || err != nil || id < 0 || strconv.FormatInt(id, 10) != number {
					return ErrDataScopeDenied
				}
				local.DeptId = id
			}
			if !canDelegateRoute(local, role, route, actions, byDomain[domain], targets) {
				return ErrDataScopeDenied
			}
		}
	}
	return nil
}

func affectedBindings(bindings []scopeBinding, domain string) []scopeBinding {
	if domain == "*" {
		return bindings
	}
	var result []scopeBinding
	for _, b := range bindings {
		if b.Domain == domain || b.Domain == "*" {
			result = append(result, b)
		}
	}
	return result
}

func canDelegateRoute(actor UserActor, role *SysRole, route delegationRoute, actions map[UserScopeAction]bool, policies []UserRoleScope, bindings []scopeBinding) bool {
	if !slices.ContainsFunc(policies, func(p UserRoleScope) bool { return policyCoversRoute(p, route) }) {
		return false
	}
	for action := range actions {
		value := role.ReadDataScope
		switch action.Kind {
		case "write":
			value = role.WriteDataScope
		case "export":
			value = role.ExportDataScope
		}
		if value == "INHERIT" || value == "" {
			value = role.DataScope
		}
		scope := userDataScope{actor: actor}
		for _, p := range policies {
			if policyCoversRoute(p, delegationRoute{action.Method, action.Path}) {
				scope.includeRole(p, action)
			}
		}
		if !scope.canDelegateToBindings(value, bindings) {
			return false
		}
	}
	return true
}

type scopeBinding struct {
	Domain     string `db:"domain"`
	DomainPath string `db:"domain_path"`
	UserDept   int64  `db:"user_dept"`
	UserPath   string `db:"user_path"`
	OwnUser    bool   `db:"own_user"`
}

func (s userDataScope) canDelegateToBindings(value string, bindings []scopeBinding) bool {
	if s.all {
		return true
	}
	switch value {
	case "SELF":
		if !s.self && !s.department {
			return false
		}
	case "DEPT":
		if !s.department {
			return false
		}
	case "DEPT_AND_CHILDREN":
		if !s.descendants {
			return false
		}
	default:
		return false
	}
	domain := fmt.Sprintf("dept:%d", s.actor.DeptId)
	for _, binding := range bindings {
		if value == "SELF" {
			if s.self && binding.OwnUser || s.department && binding.UserDept == s.actor.DeptId ||
				s.descendants && strings.HasPrefix(binding.UserPath, s.departmentPath) {
				continue
			}
		} else if binding.Domain == domain || s.descendants && strings.HasPrefix(binding.DomainPath, s.departmentPath) {
			continue
		}
		return false
	}
	return true
}

func (s *userDataScope) includeRole(role UserRoleScope, action UserScopeAction) {
	if !casbinauth.ValidRoleCode(role.Code) {
		return
	}
	value := role.DataScope
	if action.Kind != "" {
		if role.PolicyPath == "" || role.PolicyMethod != "*" && role.PolicyMethod != action.Method || !casbinauth.MatchPolicyPath(action.Path, role.PolicyPath) {
			return
		}
		switch action.Kind {
		case "read":
			value = role.ReadDataScope
		case "write":
			value = role.WriteDataScope
		case "export":
			value = role.ExportDataScope
		default:
			return
		}
		if value == "INHERIT" || value == "" {
			value = role.DataScope
		}
	}
	if role.Code == "super_admin" && role.Domain == "*" {
		s.all = true
		return
	}
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "ALL":
		s.all = true
	case "SELF":
		s.self = true
	case "DEPT":
		s.department = true
	case "DEPT_AND_CHILDREN":
		s.department = true
		if role.DepartmentPath != "" {
			s.descendants, s.departmentPath = true, role.DepartmentPath
		}
	}
}
