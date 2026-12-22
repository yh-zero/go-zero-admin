package model

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"go-zero-admin/pkg/exportcsv"
)

func TestAuditModuleExportLimitAndOrder(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	module := fmt.Sprintf("export_module_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM sys_audit_log WHERE module=?", module); err != nil {
			t.Error(err)
		}
	})
	// 多个动作交错插入，模块索引的顺序与实际导出顺序不同。
	if _, err := db.ExecContext(ctx, `INSERT INTO sys_audit_log(module,action,username)
 WITH RECURSIVE seq(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM seq WHERE n<99)
 SELECT ?,IF(b.n%2=0,'a','b'),'selected' FROM seq a CROSS JOIN seq b`, module); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO sys_audit_log(module,action,username) VALUES (?,'c','other')", module); err != nil {
		t.Fatal(err)
	}
	audit := &customSysAuditLogModel{&defaultSysAuditLogModel{CachedConn: sqlc.NewConnWithCache(conn, auditTestCache{})}}
	filter := AuditLogListFilter{Module: module}
	err := audit.WalkExportAudit(ctx, filter, func(*AuditLogRow) error {
		return errors.New("超限时不应输出部分记录")
	})
	if !errors.Is(err, exportcsv.ErrTooManyRows) {
		t.Fatalf("超限未被拒绝: %v", err)
	}
	filter.Username = "selected"
	var previous int64
	count := 0
	err = audit.WalkExportAudit(ctx, filter, func(row *AuditLogRow) error {
		if row.Module != module || row.Username != filter.Username || (count > 0 && row.Id >= previous) {
			return fmt.Errorf("第 %d 行筛选或排序错误", count+1)
		}
		previous = row.Id
		count++
		if count == 1 {
			_, err := db.ExecContext(ctx, "INSERT INTO sys_audit_log(module,action,username) VALUES (?,'late',?)", module, filter.Username)
			return err
		}
		return nil
	})
	if err != nil || count != exportcsv.MaxRows {
		t.Fatalf("导出 %d 行: %v", count, err)
	}
}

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
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	filter := UserListFilter{Actor: UserActor{UserId: 1, DeptId: 1}.WithAction("export", "POST", "/v1/sys/export/tasks"), Status: 1}
	const pageSize = 1000
	want, total, err := users.ListUserPage(t.Context(), filter, 1, pageSize)
	if err != nil || total == 0 {
		t.Fatalf("预期有可导出的用户: %d %v", total, err)
	}
	for page := int64(2); int64(len(want)) < total; page++ {
		rows, n, err := users.ListUserPage(t.Context(), filter, page, pageSize)
		if err != nil || n != total || len(rows) == 0 {
			t.Fatalf("获取对照用户第 %d 页失败: %d/%d %v", page, n, total, err)
		}
		want = append(want, rows...)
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
