package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestUserActionScopeUsesOnlyGrantingRoles(t *testing.T) {
	roles := []UserRoleScope{
		{Code: "invalid", DataScope: "ALL", PolicyPath: ".*", PolicyMethod: "*"},
		{Code: "invalid", DataScope: "ALL", PolicyPath: "/[", PolicyMethod: "*"},
		{Code: "reader", DataScope: "ALL", ReadDataScope: "INHERIT", WriteDataScope: "ALL", ExportDataScope: "ALL", PolicyPath: "/v1/sys/user/list", PolicyMethod: "GET"},
		{Code: "editor", DataScope: "ALL", ReadDataScope: "SELF", WriteDataScope: "DEPT", ExportDataScope: "SELF", PolicyPath: "/v1/sys/user/:id", PolicyMethod: "PUT", DepartmentPath: "/2/"},
	}
	for _, tc := range []struct {
		action UserScopeAction
		want   string
	}{
		{UserScopeAction{"read", "GET", "/v1/sys/user/list"}, "ALL"},
		{UserScopeAction{"write", "PUT", "/v1/sys/user/21"}, "DEPT"},
		{UserScopeAction{"export", "POST", "/v1/sys/export/tasks"}, ""},
	} {
		s := userDataScope{actor: UserActor{UserId: 19, DeptId: 2}}
		for _, role := range roles {
			s.includeRole(role, tc.action)
		}
		got := s.labels()
		if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || got[0] != tc.want) {
			t.Fatalf("action %v scope = %v, want %q", tc.action, got, tc.want)
		}
	}
}

func TestRoleScopeDelegationRespectsBindings(t *testing.T) {
	s := userDataScope{actor: UserActor{UserId: 10, DeptId: 3}, department: true, descendants: true, departmentPath: "/1/3/"}
	child := scopeBinding{Domain: "dept:5", DomainPath: "/1/3/5/", UserDept: 5, UserPath: "/1/3/5/"}
	outside := scopeBinding{Domain: "dept:8", DomainPath: "/1/8/", UserDept: 8, UserPath: "/1/8/"}
	if !s.canDelegateToBindings("DEPT_AND_CHILDREN", []scopeBinding{child}) || !s.canDelegateToBindings("SELF", []scopeBinding{child}) {
		t.Fatal("直属下级部门内的角色应可委派")
	}
	for _, value := range []string{"SELF", "DEPT", "DEPT_AND_CHILDREN"} {
		if s.canDelegateToBindings(value, []scopeBinding{child, outside}) {
			t.Fatalf("跨部门绑定不应获得 %s", value)
		}
	}
	if s.canDelegateToBindings("DEPT", []scopeBinding{{Domain: "*"}}) || s.canDelegateToBindings("ALL", nil) {
		t.Fatal("部门管理者不可委派全局域或全部数据")
	}
}

func TestDelegationActionsKeepConcreteTargets(t *testing.T) {
	actions, err := delegationActions([]delegationRoute{{"POST", "/v1/sys/user/37/*"}, {"GET", "/v1/sys/user/18"}})
	if err != nil || !actions[UserScopeAction{"write", "POST", "/v1/sys/user/37/password"}] ||
		!actions[UserScopeAction{"read", "GET", "/v1/sys/user/18"}] || actions[UserScopeAction{"read", "GET", "/v1/sys/user/:id"}] {
		t.Fatalf("具体账号策略的动作或对象范围不正确: %v %v", actions, err)
	}
}

func TestUserActionScopeQueriesEffectiveRolePolicies(t *testing.T) {
	_, conn := permissionTestDB(t)
	ctx := t.Context()
	rollback := errors.New("回滚测试夹具")
	err := conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		code := fmt.Sprintf("scope_test_%d", time.Now().UnixNano())
		result, err := session.ExecCtx(ctx, "INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'test',1)", code)
		if err != nil {
			return err
		}
		user, err := result.LastInsertId()
		if err != nil {
			return err
		}
		if _, err = session.ExecCtx(ctx, "INSERT INTO sys_role(name,code,data_scope,write_data_scope,export_data_scope) VALUES (?,?,'ALL','DEPT','SELF')", code, code); err != nil {
			return err
		}
		if _, err = session.ExecCtx(ctx, `INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES
('g',?,?,'dept:1',''),('p',?,'*','/v1/sys/user/list','GET'),('p',?,'dept:1','/v1/sys/user/:id','PUT'),
('p',?,'dept:1','/v1/sys/export/tasks','POST'),('p',?,'dept:2','/v1/sys/user/:id','DELETE')`,
			fmt.Sprintf("user:%d", user), strings.ToUpper(code), strings.ToUpper(code), code, code, code); err != nil {
			return err
		}
		actor := UserActor{UserId: user, DeptId: 1}
		for _, tc := range []struct{ kind, method, path, want string }{
			{"read", "GET", "/v1/sys/user/list", "ALL"}, {"write", "PUT", "/v1/sys/user/19", "DEPT"},
			{"export", "POST", "/v1/sys/export/tasks", "SELF"}, {"write", "DELETE", "/v1/sys/user/19", ""},
		} {
			scope, err := resolveUserScope(ctx, session.QueryRowsCtx, actor.WithAction(tc.kind, tc.method, tc.path))
			if tc.want == "" && errors.Is(err, ErrDataScopeDenied) {
				continue
			}
			if err != nil {
				return err
			}
			labels := scope.labels()
			if len(labels) != 1 || labels[0] != tc.want {
				return fmt.Errorf("%s %s 范围为 %v，预期 %q", tc.method, tc.path, labels, tc.want)
			}
		}
		targetCode := code + "_target"
		inserted, err := session.ExecCtx(ctx, "INSERT INTO sys_role(name,code,data_scope) VALUES (?,?,'DEPT')", targetCode, targetCode)
		if err != nil {
			return err
		}
		targetID, err := inserted.LastInsertId()
		if err != nil {
			return err
		}
		if _, err = session.ExecCtx(ctx, "INSERT INTO sys_role_menu(role_id,menu_id) VALUES (?,9001321)", targetID); err != nil {
			return err
		}
		target := &SysRole{Id: uint64(targetID), Code: targetCode, DataScope: "DEPT", WriteDataScope: "INHERIT"}
		if err := checkRoleScopeDelegation(ctx, session, target, actor); err != nil {
			return fmt.Errorf("本部门写入应可委派: %w", err)
		}
		target.WriteDataScope = "ALL"
		if err := checkRoleScopeDelegation(ctx, session, target, actor); !errors.Is(err, ErrDataScopeDenied) {
			return fmt.Errorf("写入范围扩大应被拒绝，实际 %v", err)
		}
		target.WriteDataScope = "DEPT"
		if _, err = session.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'*','/v1/sys/export/*','POST')", targetCode); err != nil {
			return err
		}
		target.ExportDataScope = "ALL"
		if err := checkRoleScopeDelegation(ctx, session, target, actor); !errors.Is(err, ErrDataScopeDenied) {
			return fmt.Errorf("旧库手工导出策略须遵循导出范围上限，实际 %v", err)
		}
		target.ExportDataScope = "SELF"
		if err := checkRoleScopeDelegation(ctx, session, target, actor); !errors.Is(err, ErrDataScopeDenied) {
			return fmt.Errorf("单个任务接口不能委派整个导出通配目录: %v", err)
		}
		if _, err = session.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:1','/v1/sys/export/*','POST')", code); err != nil {
			return err
		}
		if err := checkRoleScopeDelegation(ctx, session, target, actor); err != nil {
			return fmt.Errorf("旧策略允许委派已有的导出范围: %w", err)
		}
		if _, err = session.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES ('g','user:3',?,'dept:2')", targetCode); err != nil {
			return err
		}
		if err := checkRoleScopeDelegation(ctx, session, target, actor); !errors.Is(err, ErrDataScopeDenied) {
			return fmt.Errorf("跨部门现有绑定应被拒绝，实际 %v", err)
		}
		if _, err = session.ExecCtx(ctx, "UPDATE sys_user SET dept_id=2 WHERE id=?", user); err != nil {
			return err
		}
		if _, err = session.ExecCtx(ctx, "UPDATE casbin_rule SET v2='*' WHERE ptype='g' AND v0=? AND v1=?", fmt.Sprintf("user:%d", user), code); err != nil {
			return err
		}
		if err := CheckUserExportScope(ctx, session.QueryRowsCtx, actor); !errors.Is(err, ErrDataScopeDenied) {
			return fmt.Errorf("调岗后的旧部门导出任务应被拒绝，实际 %v", err)
		}
		if _, err = session.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE ptype='g' AND v1=?", targetCode); err != nil {
			return err
		}
		if err := checkRoleScopeDelegation(ctx, session, target, actor); !errors.Is(err, ErrDataScopeDenied) {
			return fmt.Errorf("调岗后的旧部门委派应拒绝: %v", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func TestDelegationProvesRouteCoverage(t *testing.T) {
	for _, path := range []string{"/v1/sys/user/1:id", "/v1/sys/user/prefix:name/password", "/v1/sys/user/(.+)"} {
		if _, err := delegationActions([]delegationRoute{{"GET", path}}); !errors.Is(err, ErrDataScopeDenied) {
			t.Errorf("无法证明的路径 %s 得到 %v", path, err)
		}
	}
	for _, tc := range []struct {
		grant, target string
		want          bool
	}{
		{"/v1/custom/:resource", "/v1/custom/books", true}, {"/v1/custom/:resource", "/v1/custom/目录", true}, {"/v1/custom/:resource", "/v1/custom/:id", true},
		{"/v1/custom/books", "/v1/custom/:id", false}, {"/v1/custom/books", "/v1/custom/*", false},
		{"/v1/custom/*", "/v1/custom/:id", true}, {"/v1/custom/:part", "/v1/custom/*", false},
	} {
		if got := policyCoversRoute(UserRoleScope{PolicyMethod: "GET", PolicyPath: tc.grant}, delegationRoute{"GET", tc.target}); got != tc.want {
			t.Errorf("%s 覆盖 %s = %v，预期 %v", tc.grant, tc.target, got, tc.want)
		}
	}
}

func TestDelegationRequiresPermissionsInEveryBoundDomain(t *testing.T) {
	_, conn := permissionTestDB(t)
	ctx := t.Context()
	rollback := errors.New("回滚隔离夹具")
	err := conn.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		code := fmt.Sprintf("domain_scope_%d", time.Now().UnixNano())
		targetCode := code + "_target"
		userRow, err := s.ExecCtx(ctx, "INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'test',1)", code)
		if err != nil {
			return err
		}
		userID, err := userRow.LastInsertId()
		if err != nil {
			return err
		}
		subject := fmt.Sprintf("user:%d", userID)
		if _, err = s.ExecCtx(ctx, "INSERT INTO sys_role(name,code,data_scope,read_data_scope) VALUES (?,?,'SELF','ALL')", code, code); err != nil {
			return err
		}
		result, err := s.ExecCtx(ctx, "INSERT INTO sys_role(name,code,data_scope) VALUES (?,?,'ALL')", targetCode, targetCode)
		if err != nil {
			return err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		target := &SysRole{Id: uint64(id), Code: targetCode, DataScope: "ALL"}
		actor := UserActor{UserId: userID, DeptId: 1}
		// 两个角色都保留独立且可读的业务编码。存量手工策略与菜单产生的策略使用同一判断。
		if _, err = s.ExecCtx(ctx, `INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES
('g',?,?,'dept:1',''),('p',?,'*','/v1/sys/user/list','GET'),
('g','user:3',?,'dept:2',''),('p',?,'*','/v1/sys/user/list','GET')`, subject, code, code, targetCode, targetCode); err != nil {
			return err
		}
		check := func(name string, allow bool) error {
			err := checkRoleScopeDelegation(ctx, s, target, actor)
			if allow && err != nil || !allow && !errors.Is(err, ErrDataScopeDenied) {
				return fmt.Errorf("%s: allow=%v err=%v", name, allow, err)
			}
			return nil
		}
		if err := check("本域 ALL 不能授权其他绑定域", false); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES ('g',?,?,'dept:2')", subject, code); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "UPDATE casbin_rule SET v1='dept:1' WHERE ptype='p' AND v0=?", code); err != nil {
			return err
		}
		if err := check("目标域仅持有角色但缺少策略", false); err != nil {
			return err
		}
		narrowCode := code + "_self"
		if _, err = s.ExecCtx(ctx, "INSERT INTO sys_role(name,code,data_scope) VALUES (?,?,'SELF')", narrowCode, narrowCode); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, `INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES
('g',?,?,'dept:2',''),('p',?,'dept:2','/v1/sys/user/list','GET')`, subject, narrowCode, narrowCode); err != nil {
			return err
		}
		if err := check("两域都有操作，但目标域仅 SELF，不得借用本域 ALL", false); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:2','/v1/sys/user/list','GET')", code); err != nil {
			return err
		}
		if err := check("两域拥有读取 ALL，基础 SELF 不应否决", true); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "UPDATE casbin_rule SET v2='*' WHERE ptype='g' AND v1=?", targetCode); err != nil {
			return err
		}
		if err := check("拥有两个部门不能代表全局", false); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES ('g',?,?,'*')", subject, code); err != nil {
			return err
		}
		if err := check("全局角色仍需全局操作", false); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'*','/v1/sys/user/list','GET')", code); err != nil {
			return err
		}
		if err := check("全局角色和全局读取授权", true); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'*','/v1/custom/books','GET'),('p',?,'dept:1','/v1/custom/books','GET')", targetCode, subject); err != nil {
			return err
		}
		if err := check("非用户操作同样检查域", false); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "UPDATE casbin_rule SET v1='*' WHERE ptype='p' AND v0=?", subject); err != nil {
			return err
		}
		if err := check("直接操作授权可委派普通静态资源", true); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE ptype='p' AND v0=? AND v2='/v1/sys/user/list'", code); err != nil {
			return err
		}
		if _, err = s.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'*','/v1/sys/user/list','GET')", subject); err != nil {
			return err
		}
		if err := check("用户直授权不能提供角色数据范围", false); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
