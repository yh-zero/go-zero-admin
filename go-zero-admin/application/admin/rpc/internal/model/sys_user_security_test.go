package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestPasswordResetProtectsGlobalAdministrators(t *testing.T) {
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	code := fmt.Sprintf("pw_guard_%d", time.Now().UnixNano())
	if _, err := db.ExecContext(ctx, "INSERT INTO sys_role(name,code,data_scope) VALUES (?,?,'DEPT')", code, code); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM casbin_rule WHERE ptype='p' AND v0=?", code); err != nil {
			t.Error(err)
		}
		if _, err := db.Exec("DELETE FROM sys_role WHERE code=?", code); err != nil {
			t.Error(err)
		}
	})
	newUser := func(suffix string) int64 {
		t.Helper()
		result, err := db.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,dept_id,status) VALUES (?,'initial',1,1)", code+suffix)
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec("DELETE FROM casbin_rule WHERE ptype='g' AND v0=?", fmt.Sprintf("user:%d", id)); err != nil {
				t.Error(err)
			}
			if _, err := db.Exec("DELETE FROM sys_user WHERE id=?", id); err != nil {
				t.Error(err)
			}
		})
		return id
	}
	delegate, protected, ordinary := newUser("_operator"), newUser("_protected"), newUser("_ordinary")
	if _, err := db.ExecContext(ctx, `INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES
('g',?,?,'dept:1',''),('g',?,'super_admin','*',''),('p',?,'dept:1','/v1/sys/user/:id/password','POST')`,
		fmt.Sprintf("user:%d", delegate), code, fmt.Sprintf("user:%d", protected), code); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                               string
		target                             int64
		actor                              UserActor
		expectedHash, nextHash, storedHash string
		wantErr                            error
	}{
		{"部门管理员不能重置特权用户", protected, UserActor{UserId: delegate, DeptId: 1}, "", "unused", "initial", ErrDataScopeDenied},
		{"部门管理员可重置普通用户", ordinary, UserActor{UserId: delegate, DeptId: 1}, "", "changed", "changed", nil},
		{"全局管理员可重置特权用户", protected, UserActor{UserId: 1, DeptId: 1}, "", "changed", "changed", nil},
		{"本人缺少原凭据时拒绝改密", protected, UserActor{UserId: protected, OwnAccount: true}, "", "unused", "changed", ErrDataScopeDenied},
		{"本人持过期凭据时保留现状", protected, UserActor{UserId: protected, OwnAccount: true}, "initial", "unused", "changed", ErrPasswordChanged},
		{"特权用户可持当前凭据自助改密", protected, UserActor{UserId: protected, OwnAccount: true}, "changed", "self-changed", "self-changed", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			revocations := 0
			err := users.UpdatePassword(ctx, uint64(tc.target), tc.actor, tc.expectedHash, tc.nextHash, func(_ context.Context, id int64) error {
				if id != tc.target {
					t.Fatalf("撤销会话用户错误：%d", id)
				}
				revocations++
				return nil
			})
			wantRevocations := 0
			if tc.wantErr == nil {
				wantRevocations = 1
			}
			if !errors.Is(err, tc.wantErr) || revocations != wantRevocations {
				t.Fatalf("改密结果 %v，撤销会话次数 %d", err, revocations)
			}
			var hash string
			if err := db.QueryRowContext(ctx, "SELECT password_hash FROM sys_user WHERE id=?", tc.target).Scan(&hash); err != nil || hash != tc.storedHash {
				t.Fatalf("改密后凭据状态错误：%v", err)
			}
		})
	}
}

func TestLoginFailureLockUnlockAndSuccessReset(t *testing.T) {
	dsn := os.Getenv("GOZERO_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	username := "security-lock-" + time.Now().Format("20060102150405.000000000")
	passwordHash := "$2a$10$5HrvkHotuA/EHstDstu9CO5IroSRQXjytLNM4sI095/NKC0rWo8T6"
	result, err := db.ExecContext(ctx, "INSERT INTO sys_user (username,password_hash,status) VALUES (?,?,1)", username, passwordHash)
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	userID := uint64(inserted)
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM sys_audit_log WHERE username=?", username)
		_, _ = db.Exec("DELETE FROM sys_user WHERE id=?", userID)
	})

	conn := sqlx.NewSqlConnFromDB(db)
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: sqlc.NewConnWithCache(conn, auditTestCache{}), table: "`sys_user`"}}
	for attempt := 1; attempt <= 2; attempt++ {
		locked, _, err := users.RecordLoginFailure(ctx, userID, 3, 60)
		if err != nil || locked {
			t.Fatalf("前两次失败不应锁定: attempt=%d locked=%v err=%v", attempt, locked, err)
		}
	}
	locked, lockedUntil, err := users.RecordLoginFailure(ctx, userID, 3, 60)
	if err != nil || !locked || lockedUntil <= time.Now().Unix() {
		t.Fatalf("第三次失败应锁定: locked=%v until=%d err=%v", locked, lockedUntil, err)
	}
	fresh, err := users.FindOneByUsernameForLogin(ctx, username)
	if err != nil || !fresh.LockedUntil.Valid || fresh.FailedLoginCount != 3 {
		t.Fatalf("锁定状态未持久化: %+v err=%v", fresh, err)
	}
	err = users.WithLoginUser(ctx, userID, passwordHash, func(context.Context, *SysUser) error {
		t.Fatal("锁定账号不应进入会话签发")
		return nil
	})
	if !errors.Is(err, ErrAccountLocked) {
		t.Fatalf("锁定账号签发结果错误: %v", err)
	}

	if err := users.UnlockLogin(ctx, int64(userID), UserActor{UserId: 1, DeptId: 1}); err != nil {
		t.Fatalf("管理员解锁失败: %v", err)
	}
	fresh, err = users.FindOneByUsernameForLogin(ctx, username)
	if err != nil || fresh.LockedUntil.Valid || fresh.FailedLoginCount != 0 {
		t.Fatalf("解锁后状态错误: %+v err=%v", fresh, err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE sys_user SET failed_login_count=3,locked_until=DATE_SUB(NOW(),INTERVAL 1 SECOND) WHERE id=?", userID); err != nil {
		t.Fatal(err)
	}
	locked, _, err = users.RecordLoginFailure(ctx, userID, 3, 60)
	if err != nil || locked {
		t.Fatalf("过期锁定应开始新一轮计数: locked=%v err=%v", locked, err)
	}
	var count uint64
	if err := db.QueryRowContext(ctx, "SELECT failed_login_count FROM sys_user WHERE id=?", userID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("过期锁定计数错误: count=%d err=%v", count, err)
	}

	called := false
	err = users.WithLoginUser(ctx, userID, passwordHash, func(context.Context, *SysUser) error {
		called = true
		return nil
	})
	if err != nil || !called {
		t.Fatalf("解锁后登录签发失败: called=%v err=%v", called, err)
	}
	fresh, err = users.FindOneByUsernameForLogin(ctx, username)
	if err != nil || fresh.FailedLoginCount != 0 || fresh.LockedUntil.Valid {
		t.Fatalf("登录成功后未清除失败状态: %+v err=%v", fresh, err)
	}
}

func TestSecurityEventQueryUsesCompositeIndex(t *testing.T) {
	dsn := os.Getenv("GOZERO_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT COUNT(DISTINCT INDEX_NAME) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='sys_audit_log' AND INDEX_NAME='idx_user_module_action_created'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("安全事件复合索引缺失: count=%d err=%v", count, err)
	}
	// 空表时优化器可能优先按主键顺序扫描 idx_user。用同结构、固定分布的连接级临时表验证实际计划。
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(t.Context(), "CREATE TEMPORARY TABLE audit_probe LIKE sys_audit_log"); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(context.Background(), "DROP TEMPORARY TABLE IF EXISTS audit_probe")
	if _, err := conn.ExecContext(t.Context(), `INSERT INTO audit_probe (user_id,module,action)
 WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<1000)
 SELECT 1+MOD(n,10),IF(MOD(n,33)=0,'security','sys/user'),IF(MOD(n,33)=0,'login_success','read') FROM seed`); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := conn.QueryRowContext(t.Context(), "EXPLAIN FORMAT=TREE SELECT id FROM audit_probe WHERE user_id=1 AND module='security' AND action='login_success' AND created_at>=FROM_UNIXTIME(0) ORDER BY id DESC LIMIT 100").Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "idx_user_module_action_created") {
		t.Fatalf("安全事件查询未使用复合索引: %s", plan)
	}
}
