package model

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/casbinauth"
)

func TestSharedMenuAssignmentQueries(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	s := sqlx.NewSessionFromTx(tx)
	if err := bumpPolicyRevision(ctx, s); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("menu_batch_%d", time.Now().UnixNano())
	insert := func(q string, args ...any) int64 {
		t.Helper()
		result, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	menuID := insert("INSERT INTO sys_menu(title,type) VALUES (?,2)", name)
	userID := insert("INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'x',1)", name)
	firstRole := insert(`INSERT INTO sys_role(name,code)
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<129)
SELECT ?,CONCAT(?,n) FROM seq`, name, name)
	insert("INSERT INTO sys_role_menu(role_id,menu_id) SELECT id,? FROM sys_role WHERE name=?", menuID, name)
	var apiID int64
	if err := s.QueryRowCtx(ctx, &apiID, "SELECT id FROM sys_api WHERE method='GET' AND path='/v1/sys/dict/list'"); err != nil {
		t.Fatal(err)
	}
	// 有第一个角色的分配权，不能代替其余角色的分配权。
	subject := fmt.Sprintf("user:%d", userID)
	insert("INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:1',?,'POST')", subject, RoleMenuOperationPath(uint64(firstRole)))
	if err := updateMenuPolicies(ctx, s, menuID, []int64{apiID}, UserActor{UserId: userID, DeptId: 1}, false); !errors.Is(err, ErrRoleMenuAssignmentDenied) {
		t.Fatalf("只有单个角色的分配权应拒绝修改共享菜单，错误 %v", err)
	}
	insert("INSERT INTO casbin_rule(ptype,v0,v1,v2) SELECT 'g',?,code,'dept:1' FROM sys_role WHERE name=?", subject, name)
	counter := &userRoleSQLCounter{Session: s}
	if err := updateMenuPolicies(ctx, counter, menuID, []int64{apiID, apiID}, UserActor{UserId: 1, DeptId: 1}, false); err != nil {
		t.Fatal(err)
	}
	t.Logf("修改 129 个角色共享的菜单映射，共 %d 条 SQL，重建策略 %d 批", counter.queries, counter.rebuilds)
	if counter.queries > 10 || counter.rebuilds != 2 {
		t.Error("超级管理员的分配权和身份应在同一策略版本内复用，策略仍按角色分批重建")
	}
	var count int
	if err := s.QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM casbin_rule p JOIN sys_role r ON p.v0=r.code
WHERE r.name=? AND p.ptype='p' AND p.v1='dept:1' AND p.v2='/v1/sys/dict/list' AND p.v3='GET'`, name); err != nil || count != 129 {
		t.Fatalf("各角色应各有一条有效授权，实际 %d，错误 %v", count, err)
	}
}

func TestMenuMappingChangesActualPolicy(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	cached := sqlc.NewConnWithCache(conn, permissionTestCache{})
	menus := &customSysMenuModel{&defaultSysMenuModel{CachedConn: cached}}
	roles := &customSysRoleModel{&defaultSysRoleModel{CachedConn: cached}}
	policies := &customCasbinRuleModel{&defaultCasbinRuleModel{CachedConn: cached}}
	const route = "/v1/sys/dict/list"
	var apiID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM sys_api WHERE method='GET' AND path=?", route).Scan(&apiID); err != nil {
		t.Fatal(err)
	}
	code := fmt.Sprintf("menu_map_%d", time.Now().UnixNano())
	createActor := func(name string) UserActor {
		result, err := db.ExecContext(ctx, "INSERT INTO sys_user (username,password_hash,dept_id) VALUES (?,'test',3)", name)
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec("DELETE FROM casbin_rule WHERE v0=?", fmt.Sprintf("user:%d", id)); err != nil {
				t.Error(err)
			}
			if _, err := db.Exec("DELETE FROM sys_user WHERE id=? AND username=?", id, name); err != nil {
				t.Error(err)
			}
		})
		return UserActor{UserId: id, DeptId: 3}
	}
	recipient := createActor(code)
	editor := createActor(code + "_edit")
	super := UserActor{UserId: 1, DeptId: 1}
	menu := &SysMenu{Title: code, Name: code, Type: 2, Status: 1}
	role := &SysRole{Name: code, Code: code, DataScope: "SELF", Status: 1}
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM casbin_rule WHERE v0=? OR (ptype='g' AND v1=?)", code, code); err != nil {
			t.Error(err)
		}
		for _, stmt := range []struct {
			sql string
			arg any
		}{
			{"DELETE FROM sys_role_menu WHERE role_id=?", role.Id},
			{"DELETE FROM sys_role WHERE id=?", role.Id},
			{"DELETE FROM sys_permission WHERE menu_id=?", menu.Id},
			{"DELETE FROM sys_menu WHERE id=?", menu.Id},
		} {
			if _, err := db.Exec(stmt.sql, stmt.arg); err != nil {
				t.Error(err)
			}
		}
	})

	if err := menus.CreateWithPermissions(ctx, menu, []int64{apiID}, editor); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("未拥有路由时创建映射应拒绝: %v", err)
	}
	if err := menus.CreateWithPermissions(ctx, menu, []int64{apiID}, super); err != nil {
		t.Fatal(err)
	}
	const missingID = 1 << 60
	if _, err := db.ExecContext(ctx, "INSERT INTO sys_permission(menu_id,api_id) VALUES (?,?)", menu.Id, missingID); err != nil {
		t.Fatal(err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{apiID, missingID}, Actor: super}); !errors.Is(err, ErrInvalidMutation) {
		t.Fatalf("原样回传历史孤立映射也应拒绝: %v", err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{apiID}, Actor: super}); err != nil {
		t.Fatal(err)
	}
	if err := roles.CreateWithMenus(ctx, role, []int64{int64(menu.Id)}, super); err != nil {
		t.Fatal(err)
	}
	sub := fmt.Sprintf("user:%d", recipient.UserId)
	if _, err := db.ExecContext(ctx, "INSERT INTO casbin_rule (ptype,v0,v1,v2) VALUES ('g',?,?,'dept:3')", sub, code); err != nil {
		t.Fatal(err)
	}
	// 角色首次拥有绑定后，走正常的角色保存路径生成策略。
	ids := []int64{int64(menu.Id)}
	if err := roles.ReplaceMenus(ctx, role.Id, ids, ids, nil, super); err != nil {
		t.Fatal(err)
	}

	assertAccess := func(want bool) {
		t.Helper()
		_, rules, err := policies.ReadPolicySnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		holder, err := casbinauth.NewHolder(rules)
		if err != nil {
			t.Fatal(err)
		}
		allowed, err := holder.Enforce(sub, "dept:3", route, "GET")
		if err != nil || allowed != want {
			t.Fatalf("菜单映射实际授权为 %t，期望 %t: %v", allowed, want, err)
		}
	}
	assertAccess(true)
	nextTitle := "新标题"
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{Title: &nextTitle, Actor: editor}); err != nil {
		t.Fatal(err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{apiID, apiID}, Actor: editor}); err != nil {
		t.Fatal(err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{}, Actor: editor}); !errors.Is(err, ErrRoleMenuAssignmentDenied) {
		t.Fatalf("缺少角色分配权应拒绝: %v", err)
	}
	rejectedTitle := "应回滚"
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{Title: &rejectedTitle, ApiIds: []int64{missingID}, Actor: super}); !errors.Is(err, ErrInvalidMutation) {
		t.Fatalf("未知接口应回滚整个替换: %v", err)
	}
	row, err := menus.FindMenuRow(ctx, menu.Id)
	if err != nil || row.Title != nextTitle {
		t.Fatalf("无效映射未回滚菜单资料: %v, %v", row, err)
	}
	assertAccess(true)
	editorSub := fmt.Sprintf("user:%d", editor.UserId)
	if _, err := db.ExecContext(ctx, "INSERT INTO casbin_rule (ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:3',?,'POST')", editorSub, RoleMenuOperationPath(role.Id)); err != nil {
		t.Fatal(err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{}, Actor: editor}); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("仅有分配菜单权但缺少原业务权限应拒绝: %v", err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO casbin_rule (ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:3',?,'GET')", editorSub, route); err != nil {
		t.Fatal(err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{}, Actor: editor}); err != nil {
		t.Fatal(err)
	}
	assertAccess(false)
	var otherAPI int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM sys_api WHERE method='GET' AND path='/v1/sys/user/list'").Scan(&otherAPI); err != nil {
		t.Fatal(err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{otherAPI}, Actor: editor}); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("无权委派新业务授权时应回滚: %v", err)
	}
	if err := menus.UpdatePartial(ctx, menu.Id, MenuPatch{ApiIds: []int64{apiID}, Actor: editor}); err != nil {
		t.Fatal(err)
	}
	assertAccess(true)
}
