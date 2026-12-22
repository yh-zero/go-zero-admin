package model

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
)

func TestUserRoleBindingConflict(t *testing.T) {
	db, conn := permissionTestDB(t)
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	ctx := t.Context()
	name := fmt.Sprintf("binding_%d", time.Now().UnixNano())
	result, err := db.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'x',1)", name)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	subject := fmt.Sprintf("user:%d", id)
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM casbin_rule WHERE ptype='g' AND v0=?", subject); err != nil {
			t.Error(err)
		}
		if _, err := db.Exec("DELETE FROM sys_user WHERE id=? AND username=?", id, name); err != nil {
			t.Error(err)
		}
	})
	actor := UserActor{UserId: 1, DeptId: 1}
	_, original, err := users.FindScopedUserDetail(ctx, id, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(original.RoleIds) != 0 || len(original.Version) != 64 {
		t.Fatalf("新用户绑定快照错误: %+v", original)
	}
	if err := users.UpdatePartial(ctx, id, actor, UserPatch{UpdateRoles: true}); !errors.Is(err, ErrInvalidMutation) {
		t.Fatalf("缺少绑定版本应拒绝: %v", err)
	}
	otherDept := int64(2)
	if err := users.UpdatePartial(ctx, id, actor, UserPatch{DeptId: &otherDept}); !errors.Is(err, ErrInvalidMutation) {
		t.Fatalf("变更主部门也需要绑定版本: %v", err)
	}
	// 模拟两个基于同一份详情并发提交的表单。
	var roleIDs []int64
	for i := 0; i < 2; i++ {
		code := fmt.Sprintf("%s_%d", name, i)
		result, err := db.ExecContext(ctx, "INSERT INTO sys_role(name,code) VALUES (?,?)", code, code)
		if err != nil {
			t.Fatal(err)
		}
		roleID, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		roleIDs = append(roleIDs, roleID)
		t.Cleanup(func() {
			if _, err := db.Exec("DELETE FROM casbin_rule WHERE ptype='p' AND v0=?", code); err != nil {
				t.Error(err)
			}
			if _, err := db.Exec("DELETE FROM sys_role WHERE id=? AND code=?", roleID, code); err != nil {
				t.Error(err)
			}
		})
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, roleID := range roleIDs {
		go func() {
			<-start
			results <- users.UpdatePartial(ctx, id, actor, UserPatch{UpdateRoles: true, RoleIds: []int64{roleID}, ExpectedRoleBindingsVersion: original.Version})
		}()
	}
	close(start)
	first, second := <-results, <-results
	if !(first == nil && errors.Is(second, ErrUserRoleConflict) || second == nil && errors.Is(first, ErrUserRoleConflict)) {
		t.Fatalf("应仅允许一个更新: %v, %v", first, second)
	}
	_, beforeMove, err := users.FindScopedUserDetail(ctx, id, actor)
	if err != nil || len(beforeMove.RoleIds) != 1 {
		t.Fatalf("角色快照: %+v %v", beforeMove, err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE casbin_rule SET v2='dept:2' WHERE ptype='g' AND v0=?", subject); err != nil {
		t.Fatal(err)
	}
	_, moved, err := users.FindScopedUserDetail(ctx, id, actor)
	if err != nil || !slices.Equal(moved.RoleIds, beforeMove.RoleIds) || moved.Version == beforeMove.Version {
		t.Fatalf("仅变更绑定域也应改变快照: %+v %v", moved, err)
	}
	remark := "不应因冲突写入"
	if err = users.UpdatePartial(ctx, id, actor, UserPatch{UpdateRoles: true, ExpectedRoleBindingsVersion: beforeMove.Version, Remark: &remark}); !errors.Is(err, ErrUserRoleConflict) {
		t.Fatalf("旧域版本应冲突: %v", err)
	}
	user, latest, err := users.FindScopedUserDetail(ctx, id, actor)
	if err != nil || user.Remark == remark || !slices.Equal(latest.RoleIds, moved.RoleIds) {
		t.Fatalf("冲突应整体回滚: %v", err)
	}
	if err = users.UpdatePartial(ctx, id, actor, UserPatch{UpdateRoles: true, ExpectedRoleBindingsVersion: latest.Version}); err != nil {
		t.Fatalf("重读后应允许清空: %v", err)
	}
	if err = users.UpdatePartial(ctx, id, actor, UserPatch{Remark: &remark}); err != nil {
		t.Fatalf("普通字段编辑不需要绑定版本: %v", err)
	}
	_, empty, err := users.FindScopedUserDetail(ctx, id, actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = users.UpdatePartial(ctx, id, actor, UserPatch{DeptId: &otherDept, ExpectedRoleBindingsVersion: empty.Version}); err != nil {
		t.Fatalf("携带当前快照应可变更主部门: %v", err)
	}
	if err = users.UpdatePartial(ctx, id, actor, UserPatch{UpdateRoles: true, RoleIds: roleIDs, ExpectedRoleBindingsVersion: empty.Version}); !errors.Is(err, ErrUserRoleConflict) {
		t.Fatalf("主部门变更后不能用旧版本新增角色: %v", err)
	}
}
