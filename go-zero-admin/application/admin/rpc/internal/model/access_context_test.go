package model

import (
	"context"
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
	users := &customSysUserModel{&defaultSysUserModel{CachedConn: cc}}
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
		old, err := depts.ListMyDepartments(ctx, id, super)
		if err != nil {
			t.Fatal(err)
		}
		var want []int64
		for _, d := range old {
			want = append(want, d.Id)
		}
		before := conn.queries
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
