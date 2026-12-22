package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type userRoleSQLCounter struct {
	sqlx.Session
	locks, inserts    []int
	queries, rebuilds int
}

type roleCountingConn struct {
	sqlx.SqlConn
	counter *userRoleSQLCounter
}

func (c roleCountingConn) TransactCtx(ctx context.Context, fn func(context.Context, sqlx.Session) error) error {
	return c.SqlConn.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		*c.counter = userRoleSQLCounter{Session: s}
		return fn(ctx, c.counter)
	})
}

func (c *userRoleSQLCounter) record(query string, args []any) {
	c.queries++
	if strings.HasPrefix(query, "DELETE FROM casbin_rule WHERE ptype='p'") {
		c.rebuilds++
	}
	if strings.HasSuffix(query, "FOR UPDATE") {
		c.locks = append(c.locks, len(args))
	}
	if strings.HasPrefix(query, "INSERT INTO casbin_rule") && strings.Contains(query, "('g',") {
		c.inserts = append(c.inserts, len(args)/3)
	}
}

func (c *userRoleSQLCounter) QueryRowCtx(ctx context.Context, dest any, q string, args ...any) error {
	c.record(q, args)
	return c.Session.QueryRowCtx(ctx, dest, q, args...)
}

func (c *userRoleSQLCounter) QueryRowsCtx(ctx context.Context, dest any, q string, args ...any) error {
	c.record(q, args)
	return c.Session.QueryRowsCtx(ctx, dest, q, args...)
}

func (c *userRoleSQLCounter) ExecCtx(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.record(q, args)
	return c.Session.ExecCtx(ctx, q, args...)
}

func TestReplaceUserRolesBatches(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	s := sqlx.NewSessionFromTx(tx)
	name := fmt.Sprintf("batch_%d", time.Now().UnixNano())
	result, err := tx.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'x',1)", name)
	if err != nil {
		t.Fatal(err)
	}
	userID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	subject := fmt.Sprintf("user:%d", userID)
	user := &SysUser{Id: uint64(userID), DeptId: sql.NullInt64{Int64: 1, Valid: true}}
	replace := func(session sqlx.Session, roleIDs []int64) error {
		return updateUserRoles(ctx, session, user, 1, UserPatch{UpdateRoles: true, RoleIds: roleIDs})
	}
	// 128 个普通角色和内置超级管理员，跨越一个批次。
	if _, err := tx.ExecContext(ctx, `INSERT INTO sys_role(name,code)
WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<128)
SELECT ?,CONCAT(?,n) FROM seq`, name, name); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	if err := s.QueryRowsCtx(ctx, &ids, "SELECT id FROM sys_role WHERE name=? OR code='super_admin' ORDER BY id DESC", name); err != nil || len(ids) != 129 {
		t.Fatalf("测试角色数量 %d，错误 %v", len(ids), err)
	}
	request := append(slices.Clone(ids), ids[0])
	input := slices.Clone(request)
	counter := &userRoleSQLCounter{Session: s}
	if err := replace(counter, request); err != nil {
		t.Fatal(err)
	}
	t.Logf("129 个不同角色，共 %d 条 SQL，其中锁定角色 %d 条，写入绑定 %d 条", counter.queries, len(counter.locks), len(counter.inserts))
	if counter.queries > 9 || !slices.Equal(counter.locks, []int{128, 1}) || !slices.Equal(counter.inserts, []int{128, 1}) || !slices.Equal(request, input) {
		t.Error("角色锁定和绑定应分批去重，不能改写调用方切片")
	}
	var count int
	if err := s.QueryRowCtx(ctx, &count, `SELECT COUNT(*) FROM casbin_rule WHERE ptype='g' AND v0=?
AND ((v1='super_admin' AND v2='*') OR (v1<>'super_admin' AND v2='dept:1'))`, subject); err != nil || count != len(ids) {
		t.Fatalf("全局和部门域的有效绑定数 %d，错误 %v", count, err)
	}
	// 同一批中仅一个角色有菜单，且仅它拥有额外部门域，策略不能在角色间串用。
	if _, err := tx.ExecContext(ctx, "INSERT INTO sys_role_menu(role_id,menu_id) VALUES (?,9001320)", ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2) SELECT 'g',?,code,'dept:2' FROM sys_role WHERE id=?", subject, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := replace(s, request); err != nil {
		t.Fatal(err)
	}
	var granted []string
	if err := s.QueryRowsCtx(ctx, &granted, `SELECT CONCAT(r.id,':',p.v1) FROM casbin_rule p JOIN sys_role r ON r.code=p.v0
WHERE r.name=? AND p.ptype='p' AND p.v2='/v1/sys/user/create' AND p.v3='POST' ORDER BY p.v1`, name); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(granted, []string{fmt.Sprintf("%d:dept:1", ids[0]), fmt.Sprintf("%d:dept:2", ids[0])}) {
		t.Fatalf("批量策略重建的角色或部门域不符：%v", granted)
	}
	// 旧绑定可以保留停用角色和附加域，不能在更新时把它们重建成当前主部门。
	if _, err = tx.ExecContext(ctx, "UPDATE sys_role SET status=2 WHERE id=?", ids[0]); err != nil {
		t.Fatal(err)
	}
	counter = &userRoleSQLCounter{Session: s}
	if err := replace(counter, ids[:1]); err != nil || len(counter.inserts) != 0 {
		t.Fatalf("保留旧角色不应新增绑定，错误 %v", err)
	}
	if err := s.QueryRowCtx(ctx, &count, "SELECT COUNT(*) FROM casbin_rule WHERE ptype='g' AND v0=?", subject); err != nil || count != 2 {
		t.Fatalf("仅应保留原角色的两个域，实际 %d，错误 %v", count, err)
	}
	if err := replace(s, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sys_role SET deleted_at=NOW() WHERE id=?", ids[1]); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []int64{ids[0], ids[1], 0, -1} {
		if err := replace(s, []int64{ids[2], invalid}); !errors.Is(err, ErrInvalidMutation) {
			t.Fatalf("新分配停用、软删或无效角色时应拒绝，错误 %v", err)
		}
	}
	if err := s.QueryRowCtx(ctx, &count, "SELECT COUNT(*) FROM casbin_rule WHERE ptype='g' AND v0=?", subject); err != nil || count != 0 {
		t.Fatalf("清空后校验失败不应留下部分绑定，实际 %d，错误 %v", count, err)
	}
	// 历史编码可能与角色表大小写不同，不能重复分配、删除原域或拒绝保留停用角色。
	if _, err := tx.ExecContext(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2) SELECT 'g',?,UPPER(code),'dept:2' FROM sys_role WHERE id IN (?,?)", subject, ids[0], ids[2]); err != nil {
		t.Fatal(err)
	}
	counter = &userRoleSQLCounter{Session: s}
	if err := replace(counter, []int64{ids[0], ids[2]}); err != nil || len(counter.inserts) != 0 {
		t.Fatalf("历史绑定不应重新分配，错误 %v", err)
	}
	if err := s.QueryRowCtx(ctx, &count, "SELECT COUNT(*) FROM casbin_rule WHERE ptype='g' AND v0=? AND v2='dept:2'", subject); err != nil || count != 2 {
		t.Fatalf("历史域绑定应全部保留，实际 %d，错误 %v", count, err)
	}
	var deletedCode string
	if err := s.QueryRowCtx(ctx, &deletedCode, "SELECT code FROM sys_role WHERE id=?", ids[1]); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{deletedCode, name + "_missing"} {
		if _, err := tx.ExecContext(ctx, "SAVEPOINT old_binding"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES ('g',?,?,'dept:1')", subject, code); err != nil {
			t.Fatal(err)
		}
		if err := replace(s, []int64{ids[1]}); !errors.Is(err, ErrInvalidMutation) {
			t.Fatalf("应优先拒绝本次请求中的无效角色，错误 %v", err)
		}
		if err := replace(s, nil); !errors.Is(err, sqlx.ErrNotFound) {
			t.Fatalf("旧绑定指向已删除或不存在的角色应拒绝写入，错误 %v", err)
		}
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT old_binding"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUserRolesPolicyRollbackAndCache(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	spy := new(roleCacheSpy)
	counter := new(userRoleSQLCounter)
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: sqlc.NewConnWithCache(roleCountingConn{conn, counter}, spy)}}
	name := fmt.Sprintf("roles_%d", time.Now().UnixNano())
	user := &SysUser{Username: name, PasswordHash: "fixture", DeptId: sql.NullInt64{Int64: 1, Valid: true}, Status: 1}
	result, err := db.ExecContext(ctx, "INSERT INTO sys_role(name,code) VALUES (?,?)", name, name)
	if err != nil {
		t.Fatal(err)
	}
	roleID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup := func(q string, args ...any) {
			if _, err := db.Exec(q, args...); err != nil {
				t.Error(err)
			}
		}
		cleanup("DELETE FROM casbin_rule WHERE (ptype='p' AND v0=?) OR (ptype='g' AND v1=?)", name, name)
		cleanup("DELETE FROM sys_user WHERE id=? AND username=?", user.Id, name)
		cleanup("DELETE FROM sys_role_menu WHERE role_id=?", roleID)
		cleanup("DELETE FROM sys_role WHERE id=? AND code=?", roleID, name)
	})
	if _, err := db.ExecContext(ctx, "INSERT INTO sys_role_menu(role_id,menu_id) VALUES (?,9001320)", roleID); err != nil {
		t.Fatal(err)
	}
	actor := UserActor{UserId: 1, DeptId: 1}
	if err := users.CreateWithRoles(ctx, user, actor, []int64{roleID, roleID}); err != nil {
		t.Fatal(err)
	}
	target := int64(user.Id)
	deptID := int64(1)
	keys := []string{fmt.Sprintf("%s%d", cacheGozeroAdminSysUserIdPrefix, target), cacheGozeroAdminSysUserUsernamePrefix + name}
	check := func(want int, invalidated []string) UserRoleSnapshot {
		t.Helper()
		_, snapshot, err := users.FindScopedUserDetail(ctx, target, actor)
		if err != nil || len(snapshot.RoleIds) != want {
			t.Fatalf("绑定数量应为 %d，实际 %d，错误 %v", want, len(snapshot.RoleIds), err)
		}
		var domains []string
		if err := conn.QueryRowsCtx(ctx, &domains, "SELECT v1 FROM casbin_rule WHERE ptype='p' AND v0=? AND v2='/v1/sys/user/create' AND v3='POST'", name); err != nil ||
			len(domains) != want || want == 1 && domains[0] != fmt.Sprintf("dept:%d", deptID) {
			t.Fatalf("部门 %d 的接口授权数量应为 %d，实际授权域 %v，错误 %v", deptID, want, domains, err)
		}
		if !slices.Equal(spy.deleted, invalidated) {
			t.Fatalf("提交后失效的用户缓存键不符，数量 %d", len(spy.deleted))
		}
		spy.deleted = nil
		return snapshot
	}
	snapshot := check(1, keys)
	clearRoles := UserPatch{UpdateRoles: true, ExpectedRoleBindingsVersion: snapshot.Version}
	owner := UserActor{UserId: target, DeptId: 1, OwnAccount: true}
	if err := users.UpdatePartial(ctx, target, owner, clearRoles); !errors.Is(err, ErrRoleAssignmentForbidden) {
		t.Fatalf("普通用户不能自行修改角色，错误 %v", err)
	}
	check(1, nil)
	disabled := int32(2)
	failed := errors.New("模拟撤销会话失败")
	patch := clearRoles
	patch.Status = &disabled
	patch.PrepareStatus = func(context.Context, int64) error { return failed }
	if err := users.UpdatePartial(ctx, target, actor, patch); !errors.Is(err, failed) {
		t.Fatalf("撤销会话失败应回滚，错误 %v", err)
	}
	check(1, nil)
	remark := "未提交角色字段"
	if err := users.UpdatePartial(ctx, target, actor, UserPatch{Remark: &remark}); err != nil {
		t.Fatal(err)
	}
	snapshot = check(1, keys)
	deptID = 2
	move := UserPatch{DeptId: &deptID, UpdateRoles: true, RoleIds: []int64{roleID}, ExpectedRoleBindingsVersion: snapshot.Version}
	if err := users.UpdatePartial(ctx, target, actor, move); err != nil {
		t.Fatal(err)
	}
	t.Logf("同时修改主部门并提交角色，共 %d 条 SQL，重建策略 %d 批", counter.queries, counter.rebuilds)
	if counter.rebuilds != 1 {
		t.Error("同时修改主部门并提交角色应在迁移绑定后只重建一次")
	}
	snapshot = check(1, keys)
	deptID = 1
	if err := users.UpdatePartial(ctx, target, actor, UserPatch{DeptId: &deptID, ExpectedRoleBindingsVersion: snapshot.Version}); err != nil {
		t.Fatalf("省略角色只修改主部门时应迁移原授权，错误 %v", err)
	}
	clearRoles.ExpectedRoleBindingsVersion = check(1, keys).Version
	if err := users.UpdatePartial(ctx, target, actor, clearRoles); err != nil {
		t.Fatal(err)
	}
	check(0, keys)
}
