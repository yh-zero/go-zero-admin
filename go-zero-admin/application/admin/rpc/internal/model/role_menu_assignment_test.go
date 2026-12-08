package model

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
)

func TestRoleMenuChangesRequireAssignmentPermission(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	roles := &customSysRoleModel{&defaultSysRoleModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	prefix := fmt.Sprintf("menu_assign_%d", time.Now().UnixNano())
	create := func(suffix string) *SysRole {
		return &SysRole{Code: prefix + suffix, Name: prefix + suffix, Status: 1, DataScope: "SELF"}
	}
	editor, target, initial := create("_editor"), create("_target"), create("_initial")
	exec := func(query string, args ...any) int64 {
		t.Helper()
		res, err := db.ExecContext(ctx, query, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	cleanup := func(query string, args ...any) {
		t.Cleanup(func() {
			if _, err := db.Exec(query, args...); err != nil {
				t.Error(err)
			}
		})
	}
	userID := exec("INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'test',1)", prefix)
	cleanup("DELETE FROM sys_user WHERE id=? AND username=?", userID, prefix)
	menuID := exec("INSERT INTO sys_menu(title,type) VALUES (?,2)", prefix)
	cleanup("DELETE FROM sys_menu WHERE id=? AND title=?", menuID, prefix)
	for _, role := range []*SysRole{editor, target, initial} {
		cleanup("DELETE FROM sys_role WHERE code=?", role.Code)
		cleanup("DELETE rm FROM sys_role_menu rm JOIN sys_role r ON r.id=rm.role_id WHERE r.code=?", role.Code)
		cleanup("DELETE FROM casbin_rule WHERE (ptype='p' AND v0=?) OR (ptype='g' AND v1=?)", role.Code, role.Code)
	}
	editor.Id = uint64(exec("INSERT INTO sys_role(code,name) VALUES (?,?)", editor.Code, editor.Name))
	exec("INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('g',?,?,'dept:1',''),('p',?,'dept:1','/v1/sys/role/:id','PUT')",
		fmt.Sprintf("user:%d", userID), editor.Code, editor.Code)
	actor := UserActor{UserId: userID, DeptId: 1}
	menus := []int64{menuID}
	if err := roles.CreateWithMenus(ctx, target, nil, actor); err != nil {
		t.Fatalf("建空角色应成功: %v", err)
	}
	if err := roles.CreateWithMenus(ctx, initial, menus, actor); !errors.Is(err, ErrRoleMenuAssignmentDenied) {
		t.Fatalf("预设菜单应拒绝: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM sys_role WHERE code=?", initial.Code).Scan(&count); err != nil || count != 0 {
		t.Fatalf("被拒绝的创建应回滚: %d %v", count, err)
	}
	note := "允许保存资料"
	if err := roles.UpdatePartial(ctx, target.Id, RolePatch{Actor: actor, Description: &note}); err != nil {
		t.Fatalf("仅修改角色资料应成功: %v", err)
	}
	changed := "与菜单一起被拒绝"
	patch := RolePatch{Actor: actor, Description: &changed, MenuIds: menus, UpdateMenus: true}
	// 其他角色的同一方法、其他部门的通用授权都不能授予当前角色。
	exec("INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:1',?,'POST'),('p',?,'dept:2','/v1/sys/role/:id/menus','POST')",
		editor.Code, fmt.Sprintf("/v1/sys/role/%d/menus", editor.Id), editor.Code)
	if err := roles.UpdatePartial(ctx, target.Id, patch); !errors.Is(err, ErrRoleMenuAssignmentDenied) {
		t.Fatalf("通用更新含菜单应拒绝: %v", err)
	}
	var description string
	if err := db.QueryRow("SELECT description FROM sys_role WHERE id=?", target.Id).Scan(&description); err != nil || description != note {
		t.Fatalf("同时更新的资料应回滚: %q %v", description, err)
	}
	if err := roles.ReplaceMenus(ctx, target.Id, nil, menus, nil, actor); !errors.Is(err, ErrRoleMenuAssignmentDenied) {
		t.Fatalf("专用分配入口应拒绝: %v", err)
	}
	grantID := exec("INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:1','/v1/sys/role/:id/menus','POST')", editor.Code)
	if err := roles.CreateWithMenus(ctx, initial, menus, actor); err != nil {
		t.Fatalf("拥有分配权应可预设菜单: %v", err)
	}
	if err := roles.UpdatePartial(ctx, target.Id, patch); err != nil {
		t.Fatalf("拥有分配权应可编辑授权: %v", err)
	}
	if err := roles.ReplaceMenus(ctx, initial.Id, menus, nil, nil, actor); err != nil {
		t.Fatalf("拥有分配权应可通过专用入口清空授权: %v", err)
	}
	exec("DELETE FROM casbin_rule WHERE id=? AND v0=?", grantID, editor.Code)
	if err := roles.UpdatePartial(ctx, target.Id, RolePatch{Actor: actor, UpdateMenus: true, ExpectedMenuIds: menus}); !errors.Is(err, ErrRoleMenuAssignmentDenied) {
		t.Fatalf("通用入口显式清空也需要分配权: %v", err)
	}
	if err := roles.ReplaceMenus(ctx, target.Id, menus, nil, nil, actor); !errors.Is(err, ErrRoleMenuAssignmentDenied) {
		t.Fatalf("撤销分配权后不能清空授权: %v", err)
	}
	saved, err := roles.ListMenuIdsByRole(ctx, int64(target.Id))
	if err != nil || !slices.Equal(saved, menus) {
		t.Fatalf("拒绝后菜单应保持不变: %v %v", saved, err)
	}
}
