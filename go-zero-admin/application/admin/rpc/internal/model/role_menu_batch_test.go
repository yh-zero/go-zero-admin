package model

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestReplaceRoleMenusBatches(t *testing.T) {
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
	name := fmt.Sprintf("role_menus_%d", time.Now().UnixNano())
	result, err := tx.ExecContext(ctx, "INSERT INTO sys_role(name,code) VALUES (?,?)", name, name)
	if err != nil {
		t.Fatal(err)
	}
	roleID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sys_menu(title,type)
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<129)
SELECT ?,2 FROM seq`, name); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	if err := s.QueryRowsCtx(ctx, &ids, "SELECT id FROM sys_menu WHERE title=? ORDER BY id", name); err != nil || len(ids) != 129 {
		t.Fatalf("测试菜单数量 %d，错误 %v", len(ids), err)
	}
	checkMenus := func() {
		t.Helper()
		var saved []int64
		if err := s.QueryRowsCtx(ctx, &saved, roleMenuIdsQuery, roleID); err != nil || !slices.Equal(saved, ids) {
			t.Fatalf("应完整保留 129 个不同菜单，实际 %d 个，错误 %v", len(saved), err)
		}
	}
	// 把重复项放在批次边界之后，验证整次请求先去重再分批。
	request := append(slices.Clone(ids), ids[0])
	counter := &userRoleSQLCounter{Session: s}
	if err := replaceRoleMenus(ctx, counter, uint64(roleID), nil, request); err != nil {
		t.Fatal(err)
	}
	t.Logf("为一个角色分配 129 个不同菜单，共 %d 条 SQL", counter.queries)
	// 一次锁定、一次删除、两次插入、一次查询角色编码、两次同步策略。
	if counter.queries != 7 || !slices.Equal(counter.locks, []int{129}) || counter.rebuilds != 1 {
		t.Error("应一次锁定全部菜单、分批写入并只重建一次策略")
	}
	checkMenus()

	invalid := append(slices.Clone(ids[1:]), 1<<60)
	if err := replaceRoleMenus(ctx, s, uint64(roleID), ids, invalid); !errors.Is(err, ErrInvalidMutation) {
		t.Fatalf("后续批次包含不存在的菜单时应拒绝，错误 %v", err)
	}
	checkMenus()
}
