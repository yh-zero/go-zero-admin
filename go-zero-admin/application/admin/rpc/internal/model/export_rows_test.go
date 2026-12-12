package model

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
)

func TestExportWhileAppendingAudit(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	name := fmt.Sprintf("audit_export_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM sys_audit_log WHERE username=?", name); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.ExecContext(ctx, `INSERT INTO sys_audit_log(username,module,action)
 WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<530)
 SELECT ?,'export','read' FROM seq`, name); err != nil {
		t.Fatal(err)
	}
	var expected, got []int64
	if err := conn.QueryRowsCtx(ctx, &expected, "SELECT id FROM sys_audit_log WHERE username=? ORDER BY id DESC", name); err != nil {
		t.Fatal(err)
	}
	audit := &customSysAuditLogModel{&defaultSysAuditLogModel{CachedConn: sqlc.NewConnWithCache(conn, auditTestCache{})}}
	err := audit.WalkExportAudit(ctx, AuditLogListFilter{Username: name}, func(row *AuditLogRow) error {
		got = append(got, row.Id)
		if len(got) == 1 {
			_, err := db.ExecContext(ctx, "INSERT INTO sys_audit_log(username,module,action) VALUES (?,'export','late')", name)
			return err
		}
		return nil
	})
	if err != nil || len(expected) != 530 || !slices.Equal(got, expected) {
		t.Fatalf("导出过程中并发新增影响了快照: %d/%d: %v", len(got), len(expected), err)
	}
}

func TestExportUsersMatchesScope(t *testing.T) {
	_, conn := permissionTestDB(t)
	users := &customSysUserModel{&defaultSysUserModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	filter := UserListFilter{Actor: UserActor{UserId: 1, DeptId: 1}.WithAction("export", "POST", "/v1/sys/export/tasks"), Status: 1}
	want, total, err := users.ListUserPage(t.Context(), filter, 1, 10000)
	if err != nil || total == 0 {
		t.Fatalf("预期有可导出的用户: %d %v", total, err)
	}
	index := 0
	err = users.WalkExportUsers(t.Context(), filter, func(row *UserRow) error {
		if index >= len(want) || row.Id != want[index].Id || row.DeptId != want[index].DeptId || row.Username != want[index].Username {
			return fmt.Errorf("用户导出范围不符，行 %d", index)
		}
		index++
		return nil
	})
	if err != nil || int64(index) != total {
		t.Fatalf("导出用户: %d/%d %v", index, total, err)
	}
}
