package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type permissionTestCache struct{ cache.Cache }

func (permissionTestCache) DelCtx(context.Context, ...string) error { return nil }

func permissionTestDB(t *testing.T) (*sql.DB, sqlx.SqlConn) {
	t.Helper()
	dsn := os.Getenv("GOZERO_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, sqlx.NewSqlConnFromDB(db)
}

func TestRoleMenuPolicyGrantAndRevoke(t *testing.T) {
	db, conn := permissionTestDB(t)
	code := fmt.Sprintf("sync_role_%d", time.Now().UnixNano())
	username := fmt.Sprintf("sync_user_%d", time.Now().UnixNano())
	var roleID, userID int64
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM casbin_rule WHERE v0=? OR v1=?", code, code)
		_, _ = db.Exec("DELETE FROM sys_role_menu WHERE role_id=?", roleID)
		_, _ = db.Exec("DELETE FROM sys_role WHERE id=? AND code=?", roleID, code)
		_, _ = db.Exec("DELETE FROM sys_user WHERE id=? AND username=?", userID, username)
	})
	roleModel := &customSysRoleModel{defaultSysRoleModel: &defaultSysRoleModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{}), table: "`sys_role`"}}
	role := &SysRole{Name: code, Code: code, DataScope: "SELF", Status: 1}
	if err := roleModel.CreateWithMenus(t.Context(), role, []int64{9001320}, UserActor{UserId: 1}); err != nil {
		t.Fatal(err)
	}
	roleID = int64(role.Id)
	result, err := db.ExecContext(t.Context(), "INSERT INTO sys_user (username,password_hash,status) VALUES (?,'x',1)", username)
	if err != nil {
		t.Fatal(err)
	}
	userID, err = result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), "INSERT INTO casbin_rule (ptype,v0,v1,v2) VALUES ('g',?,?,?)", fmt.Sprintf("user:%d", userID), code, "dept:1"); err != nil {
		t.Fatal(err)
	}
	rebuild := withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		return rebuildRoleMenuPolicies(ctx, s, role.Id)
	})
	if err := roleModel.TransactCtx(t.Context(), rebuild); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := conn.QueryRowCtx(t.Context(), &count, "SELECT COUNT(*) FROM casbin_rule WHERE ptype='p' AND v0=? AND v1='dept:1' AND v2='/v1/sys/user/create' AND v3='POST' AND v4=''", code); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("mapped API policy not generated: %d", count)
	}
	// 菜单变更引起策略重建时，同角色的并发撤权在两种提交顺序下都应保留。
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		results <- roleModel.TransactCtx(t.Context(), rebuild)
	}()
	go func() {
		<-start
		results <- roleModel.ReplaceMenus(t.Context(), role.Id, []int64{9001320}, nil, nil, UserActor{UserId: 1})
	}()
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Errorf("并发撤权或重建失败: %v", err)
		}
	}
	if err := conn.QueryRowCtx(t.Context(), &count, "SELECT COUNT(*) FROM casbin_rule WHERE ptype='p' AND v0=?", code); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("policy not revoked: %d", count)
	}
	if err := conn.QueryRowCtx(t.Context(), &count, "SELECT COUNT(*) FROM casbin_rule WHERE ptype='p' AND v0='super_admin' AND v1='*' AND v2='/*' AND v3='*'"); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("super admin wildcard changed: %d", count)
	}
}

func TestReplaceMenuPermissionsRejectsUnknownAPI(t *testing.T) {
	_, conn := permissionTestDB(t)
	m := &customSysPermissionModel{defaultSysPermissionModel: &defaultSysPermissionModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{}), table: "`sys_permission`"}}
	if err := m.ReplaceForMenu(t.Context(), 9001302, []int64{999999999}); err == nil {
		t.Fatal("unknown API id must be rejected")
	}
}

func TestListActionCanDelegateScope(t *testing.T) {
	_, conn := permissionTestDB(t)
	for _, tc := range []struct {
		user, dept int64
		want       string
	}{
		{4, 3, "DEPT"}, {3, 2, "DEPT_AND_CHILDREN"},
	} {
		actor := UserActor{UserId: tc.user, DeptId: tc.dept}.WithAction("read", "GET", "/v1/sys/user/list")
		scope, err := resolveUserScope(t.Context(), conn.QueryRowsCtx, actor)
		if err != nil || !scope.canDelegateToBindings(tc.want, nil) || scope.canDelegateToBindings("ALL", nil) {
			t.Fatalf("用户 %d 的列表范围为 %v，预期最多 %s: %v", tc.user, scope.labels(), tc.want, err)
		}
	}
}

func TestRoleMutationsValidateOriginalAndResultingGrants(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	roles := &customSysRoleModel{&defaultSysRoleModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	code := fmt.Sprintf("mutation_bounds_%d", time.Now().UnixNano())
	owner := UserActor{UserId: 1, DeptId: 1}
	target := &SysRole{Code: code, Name: code, DataScope: "SELF", Status: 1}
	if err := roles.CreateWithMenus(ctx, target, nil, owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, stmt := range []string{"DELETE FROM casbin_rule WHERE ptype='p' AND v0=?", "DELETE FROM sys_role_menu WHERE role_id=(SELECT id FROM sys_role WHERE code=?)", "DELETE FROM sys_role WHERE code=?"} {
			if _, err := db.Exec(stmt, code); err != nil {
				t.Error(err)
			}
		}
	})
	// 单独授予分配目标角色菜单的操作，以下断言只验证新旧业务授权的委派边界。
	user, err := db.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'test',3)", code)
	if err != nil {
		t.Fatal(err)
	}
	userID, err := user.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	subject := fmt.Sprintf("user:%d", userID)
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM casbin_rule WHERE ptype='p' AND v0=?", subject); err != nil {
			t.Error(err)
		}
		if _, err := db.Exec("DELETE FROM sys_user WHERE id=? AND username=?", userID, code); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.ExecContext(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:3',?,'POST')", subject, RoleMenuOperationPath(target.Id)); err != nil {
		t.Fatal(err)
	}
	delegated := UserActor{UserId: userID, DeptId: 3}
	// 加设一个独立手工策略：替换菜单会重建策略，必须在重建前检查它。
	if _, err := db.ExecContext(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'*','/v1/custom/owner-only','POST')", code); err != nil {
		t.Fatal(err)
	}
	if err := roles.UpdatePartial(ctx, target.Id, RolePatch{Actor: delegated, UpdateMenus: true}); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("更新前须检查旧授权: %v", err)
	}
	if err := roles.ReplaceMenus(ctx, target.Id, nil, nil, nil, delegated); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("清空前须检查旧授权: %v", err)
	}
	if err := roles.SoftDeleteWithRelations(ctx, target.Id, delegated); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("删除前须检查旧授权: %v", err)
	}
	var retained int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys_role r JOIN casbin_rule p ON p.v0=r.code
WHERE r.id=? AND r.deleted_at IS NULL AND p.ptype='p' AND p.v2='/v1/custom/owner-only'`, target.Id).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("拒绝后须保留原角色和策略: %d %v", retained, err)
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM casbin_rule WHERE ptype='p' AND v0=?", code); err != nil {
		t.Fatal(err)
	}
	note := "当前域拥有权限即可修改普通资料"
	if err := roles.UpdatePartial(ctx, target.Id, RolePatch{Actor: delegated, Description: &note}); err != nil {
		t.Fatalf("可委派角色应允许更新普通字段: %v", err)
	}
	// 用户仅能委派自身拥有的动作，用测试独立 API 验证新菜单引发的授权扩大在事务中回滚。
	apiResult, err := db.ExecContext(ctx, "INSERT INTO sys_api(path,method,group_name) VALUES (?,'POST','test')", "/v1/custom/"+code)
	if err != nil {
		t.Fatal(err)
	}
	apiID, err := apiResult.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM sys_api WHERE id=?", apiID); err != nil {
			t.Error(err)
		}
	})
	menuResult, err := db.ExecContext(ctx, "INSERT INTO sys_menu(title,type) VALUES (?,2)", code)
	if err != nil {
		t.Fatal(err)
	}
	menuID, err := menuResult.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM sys_permission WHERE menu_id=? AND api_id=?", menuID, apiID); err != nil {
			t.Error(err)
		}
		if _, err := db.Exec("DELETE FROM sys_menu WHERE id=?", menuID); err != nil {
			t.Error(err)
		}
	})
	if _, err = db.ExecContext(ctx, "INSERT INTO sys_permission(menu_id,api_id) VALUES (?,?)", menuID, apiID); err != nil {
		t.Fatal(err)
	}
	original, err := roles.ListMenuIdsByRole(ctx, int64(target.Id))
	if err != nil {
		t.Fatal(err)
	}
	if err = roles.ReplaceMenus(ctx, target.Id, original, []int64{menuID}, nil, delegated); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("替换后须检查新增授权: %v", err)
	}
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_role_menu WHERE role_id=? AND menu_id=?", target.Id, menuID).Scan(&retained); err != nil || retained != 0 {
		t.Fatalf("新授权未回滚: %d %v", retained, err)
	}
	if err = roles.SoftDeleteWithRelations(ctx, target.Id, owner); err != nil {
		t.Fatal(err)
	}
}
