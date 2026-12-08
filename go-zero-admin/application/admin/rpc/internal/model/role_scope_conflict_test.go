package model

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
)

func TestConcurrentRoleScopeEditsPreserveRevocation(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	actor := UserActor{UserId: 1, DeptId: 1}
	code := fmt.Sprintf("scope_edit_%d", time.Now().UnixNano())
	role := &SysRole{Code: code, Name: code, Description: "初始说明", DataScope: "SELF", ExportDataScope: "ALL", Status: 1}
	roles := &customSysRoleModel{&defaultSysRoleModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	if err := roles.CreateWithMenus(ctx, role, nil, actor); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM sys_role WHERE id=? AND code=?", role.Id, code); err != nil {
			t.Error(err)
		}
	})

	start := make(chan struct{})
	results := make(chan error, 2)
	for _, next := range []string{"DEPT", "SELF"} {
		go func() {
			<-start
			results <- roles.UpdatePartial(ctx, role.Id, RolePatch{Actor: actor, ExportDataScope: &next, ExpectedScopes: RoleScopeValues{ExportDataScope: "ALL"}})
		}()
	}
	close(start)
	var successes, conflicts int
	for range 2 {
		err := <-results
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrRoleScopeConflict):
			conflicts++
		default:
			t.Fatalf("范围保存失败: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("同字段并发应一方成功另一方冲突: %d/%d", successes, conflicts)
	}
	note, stale, read := "新说明", "ALL", "DEPT"
	if err := roles.UpdatePartial(ctx, role.Id, RolePatch{Actor: actor, Description: &note, ExportDataScope: &stale}); !errors.Is(err, ErrInvalidMutation) {
		t.Fatalf("缺少原值的旧表单应整体拒绝: %v", err)
	}
	var description, export string
	if err := db.QueryRowContext(ctx, "SELECT description,export_data_scope FROM sys_role WHERE id=?", role.Id).Scan(&description, &export); err != nil || description != "初始说明" || export == "ALL" {
		t.Fatalf("旧表单没有完整回滚: %q %q %v", description, export, err)
	}
	if err := roles.UpdatePartial(ctx, role.Id, RolePatch{Actor: actor, Description: &note, ReadDataScope: &read, ExpectedScopes: RoleScopeValues{ReadDataScope: "INHERIT"}}); err != nil {
		t.Fatalf("更新独立字段应成功: %v", err)
	}
	var savedRead, savedExport string
	if err := db.QueryRowContext(ctx, "SELECT description,read_data_scope,export_data_scope FROM sys_role WHERE id=?", role.Id).Scan(&description, &savedRead, &savedExport); err != nil || description != note || savedRead != read || savedExport != export {
		t.Fatalf("独立更新不应恢复权限: %q %q %q %v", description, savedRead, savedExport, err)
	}
}
