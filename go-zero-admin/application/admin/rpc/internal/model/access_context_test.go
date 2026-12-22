package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type accessReadCounter struct {
	sqlx.SqlConn
	queries int
}

func (c *accessReadCounter) QueryRowsCtx(ctx context.Context, v any, query string, args ...any) error {
	c.queries++
	return c.SqlConn.QueryRowsCtx(ctx, v, query, args...)
}
func (c *accessReadCounter) QueryRowCtx(ctx context.Context, v any, query string, args ...any) error {
	c.queries++
	return c.SqlConn.QueryRowCtx(ctx, v, query, args...)
}

func TestAccessContextMatchesDepartmentPolicy(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	conn := &accessReadCounter{SqlConn: sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))}
	cc := sqlc.NewConnWithCache(conn, permissionTestCache{})
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: cc}}
	depts := &customSysDeptModel{&defaultSysDeptModel{CachedConn: cc}}
	check := func(id int64) {
		t.Helper()
		conn.queries = 0
		// 旧链路中 GetProfile 和 GetMyDepts 分别查询超级管理员状态，再列出部门。
		super, err := users.IsSuperAdmin(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = users.IsSuperAdmin(ctx, id); err != nil {
			t.Fatal(err)
		}
		old, err := depts.ListMyDepartments(ctx, id, super, false)
		if err != nil {
			t.Fatal(err)
		}
		var want []int64
		for _, d := range old {
			want = append(want, d.Id)
		}
		before := conn.queries
		compact, err := depts.ListMyDepartments(ctx, id, super, true)
		if err != nil || len(compact) != len(old) {
			t.Fatalf("部门选项与完整列表不符: %v", err)
		}
		for i, d := range compact {
			if *d != (DeptRow{Id: old[i].Id, Name: old[i].Name}) {
				t.Fatalf("部门选项顺序或字段不符，位置 %d", i)
			}
		}
		conn.queries = 0
		got, err := users.ReadAccessContext(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Revision < 1 || got.Status != 1 || !slices.Equal(got.Allowed, want) || before != 3 || conn.queries != 1 {
			t.Fatalf("身份查询或权限范围不符: %d -> %d, 部门 %v / %v", before, conn.queries, got.Allowed, want)
		}
	}
	check(1)
	name := fmt.Sprintf("ctx_%d", time.Now().UnixNano())
	res, err := tx.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,dept_id,status) VALUES (?,'fixture',1,1)", name)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	check(id)
	if _, err = tx.ExecContext(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES ('g',?,'super_admin','dept:2')", fmt.Sprintf("user:%d", id)); err != nil {
		t.Fatal(err)
	}
	check(id)
	if _, err = tx.ExecContext(ctx, "UPDATE sys_user SET status=2 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	row, err := users.ReadAccessContext(ctx, id)
	if err != nil || row.Status == 1 || len(row.Allowed) > 0 {
		t.Fatalf("停用状态未生效: %v", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sys_user SET deleted_at=NOW() WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err = users.ReadAccessContext(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("软删用户仍有效: %v", err)
	}
}

func TestResolveAccessContext(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	conn := &accessReadCounter{SqlConn: sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))}
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	exec := func(query string, args ...any) sql.Result {
		t.Helper()
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	check := func(id int64, selected, want *int64) {
		t.Helper()
		legacy, err := users.ReadAccessContext(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		conn.queries = 0
		got, err := users.ResolveAccessContext(ctx, id, selected)
		if err != nil {
			t.Fatal(err)
		}
		if conn.queries != 1 || len(got.Allowed) != 0 || got.Username != legacy.Username ||
			got.Status != legacy.Status || got.DeptID != legacy.DeptID || got.Revision != legacy.Revision || got.Revision < 1 {
			t.Fatalf("单行鉴权与原身份不符，SQL 次数 %d，快照 %+v / %+v", conn.queries, got, legacy)
		}
		if want == nil && got.ResolvedDeptID != nil {
			t.Fatalf("应拒绝选择，实际获得部门 %d", *got.ResolvedDeptID)
		}
		if want != nil && (got.ResolvedDeptID == nil || *got.ResolvedDeptID != *want) {
			t.Fatalf("未解析到预期部门 %d，主部门 %d，可用部门 %v", *want, got.DeptID, legacy.Allowed)
		}
	}
	zero, home, second, third, disabled := int64(0), int64(1), int64(2), int64(3), int64(6)
	check(1, nil, &home)
	check(1, &third, &third)
	check(1, &disabled, nil)
	check(1, &zero, nil)

	name := fmt.Sprintf("access_%d", time.Now().UnixNano())
	id, err := exec("INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'fixture',1)", name).LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	check(id, nil, &home)
	check(id, &home, &home)
	check(id, &second, nil)
	exec("INSERT INTO sys_role(name,code) VALUES (?,?)", name, name)
	subject := fmt.Sprintf("user:%d", id)
	for _, domain := range []string{"*", "dept:3", "dept:2"} {
		exec("INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES ('g',?,?,?)", subject, name, domain)
	}
	// 未分配主部门时不自动切换，即使用户有其他有效授权。普通角色的全局域不授予所有部门。
	exec("UPDATE sys_user SET dept_id=NULL WHERE id=?", id)
	check(id, nil, &zero)
	check(id, &zero, &zero)
	check(id, &home, nil)
	check(id, &third, &third)

	// 部门 2、3 的排序相同，原主部门失效时按 ID 选择，显式部门不能被静默替换。
	exec("UPDATE sys_user SET dept_id=6 WHERE id=?", id)
	check(id, nil, &second)
	check(id, &disabled, nil)
	check(id, &zero, nil)
	exec("DELETE FROM casbin_rule WHERE ptype='g' AND v0=? AND v2='dept:2'", subject)
	check(id, &second, nil)
	check(id, nil, &third)
	exec("UPDATE sys_role SET status=2 WHERE code=?", name)
	check(id, nil, &zero)
	check(id, &zero, nil)
	check(id, &third, nil)
	exec("UPDATE sys_role SET status=1,deleted_at=NOW() WHERE code=?", name)
	check(id, &third, nil)
	exec("UPDATE sys_user SET status=2,dept_id=1 WHERE id=?", id)
	check(id, &home, nil)
	check(id, nil, nil)
	exec("UPDATE sys_user SET deleted_at=NOW() WHERE id=?", id)
	if _, err = users.ResolveAccessContext(ctx, id, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("软删用户仍有效: %v", err)
	}
}
