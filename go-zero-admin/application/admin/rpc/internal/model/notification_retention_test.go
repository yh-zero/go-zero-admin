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

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/dbschema"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestNotificationRetentionRejectsInvalidBatch(t *testing.T) {
	m := NewNotificationModel(nil)
	for _, tc := range []struct{ days, batch int }{
		{-1, 10}, {0, 10}, {7, 0}, {7, -1}, {7, MaxNotificationCleanupBatch + 1},
	} {
		if n, err := m.PurgeInactive(t.Context(), tc.days, tc.batch); err == nil || n != 0 {
			t.Fatalf("无效参数 %+v 仍允许清理，影响 %d 行，错误 %v", tc, n, err)
		}
	}
}

func execNotificationSQL(t *testing.T, s sqlx.Session, query string, args ...any) {
	t.Helper()
	if _, err := s.ExecCtx(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func checkNotificationRows(t *testing.T, s sqlx.Session, notifications, reads string) {
	t.Helper()
	for query, want := range map[string]string{
		"SELECT COALESCE(GROUP_CONCAT(id ORDER BY id),'') FROM sys_notification":                                notifications,
		"SELECT COALESCE(GROUP_CONCAT(notification_id ORDER BY notification_id),'') FROM sys_notification_read": reads,
	} {
		var got string
		if err := s.QueryRowCtx(t.Context(), &got, query); err != nil || got != want {
			t.Fatalf("%s 得到 %q，预期 %q，错误 %v", query, got, want, err)
		}
	}
}

func TestNotificationRetentionScopeAndBatch(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// 固定会话时间和连接，临时表遮蔽业务表，保留期等号边界不受运行耗时影响。
	s := sqlx.NewSessionFromTx(tx)
	exec := func(query string, args ...any) {
		t.Helper()
		execNotificationSQL(t, s, query, args...)
	}
	exec("SET timestamp=UNIX_TIMESTAMP('2026-01-20 00:00:00')")
	exec("CREATE TEMPORARY TABLE schema_migrations (version BIGINT, dirty BOOLEAN)")
	exec("CREATE TEMPORARY TABLE sys_notification (id BIGINT PRIMARY KEY, status VARCHAR(16), publish_at DATETIME, expire_at DATETIME, updated_at DATETIME, deleted_at DATETIME)")
	exec("CREATE TEMPORARY TABLE sys_notification_read (notification_id BIGINT, user_id BIGINT, PRIMARY KEY(notification_id,user_id))")
	exec(`INSERT INTO sys_notification VALUES
		(1,'published','2026-01-01','2026-01-10',NOW(),NULL),
		(2,'offline','2026-01-01',NULL,'2026-01-10',NULL),
		(3,'published','2026-01-01','2026-01-12',NOW(),NULL),
		(4,'published','2026-01-01',NULL,'2026-01-01',NULL),
		(5,'published','2026-01-01','2026-01-19',NOW(),NULL),
		(6,'offline','2026-01-01','2026-01-05','2026-01-19',NULL),
		(7,'published','2026-01-01','2026-01-22',NOW(),NULL),
		(8,'published','2026-01-01','2026-01-05',NOW(),NOW()),
		(9,'published','2026-01-01','2026-01-13',NOW(),NULL),
		(10,'offline','2026-01-01',NULL,'2026-01-13',NULL),
		(11,'offline','2026-01-22',NULL,'2026-01-05',NULL),
		(12,'draft','2026-01-01','2026-01-05','2026-01-01',NULL)`)
	exec("INSERT INTO sys_notification_read VALUES (1,1),(1,2),(1,3),(1,4),(2,1),(4,1),(6,1),(9,1),(10,1)")
	const all = "1,2,3,4,5,6,7,8,9,10,11,12"
	const kept = "4,5,6,7,8,9,10,11,12"
	batch := func(want int64, notifications, reads string) {
		t.Helper()
		n, err := purgeInactiveNotifications(ctx, s, 7, 3)
		if err != nil || n != want {
			t.Fatalf("清理 %d 行，预期 %d，错误 %v", n, want, err)
		}
		checkNotificationRows(t, s, notifications, reads)
	}
	blocked := func() { batch(0, all, "1,1,1,1,2,4,6,9,10") }
	blocked()
	exec("INSERT INTO schema_migrations VALUES (?,0)", dbschema.RequiredVersion-1)
	blocked()
	exec("INSERT INTO schema_migrations VALUES (?,0)", dbschema.RequiredVersion)
	blocked()
	exec("DELETE FROM schema_migrations WHERE version=?", dbschema.RequiredVersion-1)
	exec("UPDATE schema_migrations SET dirty=1")
	blocked()
	exec("UPDATE schema_migrations SET version=?,dirty=0", dbschema.RequiredVersion+1)
	blocked()
	exec("UPDATE schema_migrations SET version=?", dbschema.RequiredVersion)
	// 第一批只够删除部分已读行，第二批继续删除已读行并回收首条通知。
	batch(3, all, "1,2,4,6,9,10")
	batch(3, "2,3,"+kept, "4,6,9,10")
	batch(2, kept, "4,6,9,10")
	batch(0, kept, "4,6,9,10")
}

func notificationTestDB(t *testing.T) (*sql.DB, sqlx.SqlConn) {
	t.Helper()
	return retentionTestDB(t, "sys_notification", "sys_notification_read", "sys_role", "casbin_rule")
}

// 不同会话无法共享临时表。仅复制隔离测试库的表结构，并在结束时删除本次创建的库。
func retentionTestDB(t *testing.T, tables ...string) (*sql.DB, sqlx.SqlConn) {
	t.Helper()
	root, conn := permissionTestDB(t)
	cfg, err := mysql.ParseDSN(os.Getenv("GOZERO_ADMIN_TEST_DSN"))
	if err != nil {
		t.Fatal("隔离库连接参数无效")
	}
	name := fmt.Sprintf("gozero_retention_%d", time.Now().UnixNano())
	execNotificationSQL(t, conn, "CREATE DATABASE "+name)
	t.Cleanup(func() {
		if _, err := root.Exec("DROP DATABASE " + name); err != nil {
			t.Errorf("清理临时库 %s 失败 %v", name, err)
		}
	})
	for _, table := range append([]string{"schema_migrations", "ai_connection"}, tables...) {
		execNotificationSQL(t, conn, "CREATE TABLE "+name+"."+table+" LIKE "+table)
	}
	cfg.DBName = name
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	testConn := sqlx.NewSqlConnFromDB(db)
	execNotificationSQL(t, testConn, "INSERT INTO schema_migrations(version,dirty) VALUES (?,0)", dbschema.RequiredVersion)
	return db, testConn
}

func TestNotificationRetentionRollbackAndConcurrentMarkRead(t *testing.T) {
	db, conn := notificationTestDB(t)
	execNotificationSQL(t, conn, `INSERT INTO sys_notification(id,title,content,audience_type,publish_at,expire_at,status,updated_at) VALUES
		(1,'a','a','ALL',NOW()-INTERVAL 30 DAY,NOW()-INTERVAL 9 DAY,'published',NOW()),
		(2,'b','b','ALL',NOW()-INTERVAL 30 DAY,NOW()-INTERVAL 8 DAY,'published',NOW()),
		(3,'c','c','ALL',NOW()-INTERVAL 30 DAY,NULL,'offline',NOW()-INTERVAL 8 DAY)`)
	execNotificationSQL(t, conn, "INSERT INTO sys_notification_read(notification_id,user_id) VALUES(3,7)")
	execNotificationSQL(t, conn, "CREATE TRIGGER fail_retention BEFORE DELETE ON sys_notification FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='rollback'")
	m := NewNotificationModel(conn)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	n, err := m.PurgeInactive(ctx, 7, 10)
	var triggerErr *mysql.MySQLError
	if n != 0 || !errors.As(err, &triggerErr) || triggerErr.Number != 1644 {
		t.Fatalf("删除通知失败时应回滚已读行，实际 %d，错误 %v", n, err)
	}
	checkNotificationRows(t, conn, "1,2,3", "3")
	execNotificationSQL(t, conn, "DROP TRIGGER fail_retention")

	// 回拨读会话时间模拟长事务。清理会话看到已过期通知，须跳过单条、全部已读持锁的通知。
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	reader := sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))
	execNotificationSQL(t, reader, "SET timestamp=UNIX_TIMESTAMP(NOW()-INTERVAL 10 DAY)")
	marks := NewNotificationModel(reader)
	actor := &adminpb.Actor{UserId: 7}
	if err := marks.MarkRead(ctx, actor, 1, false); err != nil {
		t.Fatal(err)
	}
	checkNotificationRows(t, reader, "1,2,3", "1,3")
	if err := marks.MarkRead(ctx, actor, 0, true); err != nil {
		t.Fatal(err)
	}
	checkNotificationRows(t, reader, "1,2,3", "1,2,3")
	if n, err = m.PurgeInactive(ctx, 7, 10); err != nil || n != 2 {
		t.Fatalf("并发清理应只删除下线通知及已读行，实际 %d，错误 %v", n, err)
	}
	execNotificationSQL(t, reader, "SET timestamp=DEFAULT")
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	checkNotificationRows(t, conn, "1,2", "1,2")
	if n, err = m.PurgeInactive(ctx, 7, 10); err != nil || n != 4 {
		t.Fatalf("已读提交后应清理剩余通知及已读行，实际 %d，错误 %v", n, err)
	}
	checkNotificationRows(t, conn, "", "")
}

func TestNotificationRetentionConcurrentWorkers(t *testing.T) {
	db, conn := notificationTestDB(t)
	execNotificationSQL(t, conn, `INSERT INTO sys_notification(id,title,content,audience_type,publish_at,expire_at) VALUES
		(1,'a','a','ALL',NOW()-INTERVAL 30 DAY,NOW()-INTERVAL 10 DAY),
		(2,'b','b','ALL',NOW()-INTERVAL 30 DAY,NOW()-INTERVAL 9 DAY)`)
	execNotificationSQL(t, conn, "INSERT INTO sys_notification_read(notification_id,user_id) VALUES(1,9),(2,9)")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// 第一笔事务用尽一行预算，仍持有最早到期通知的锁。第二笔应能独立清理下一条。
	if n, err := purgeInactiveNotifications(ctx, sqlx.NewSessionFromTx(tx), 7, 1); err != nil || n != 1 {
		t.Fatalf("第一批应只清理一行，实际 %d，错误 %v", n, err)
	}
	if n, err := NewNotificationModel(conn).PurgeInactive(ctx, 7, 2); err != nil || n != 2 {
		t.Fatalf("第二批应跳过首条通知，实际 %d，错误 %v", n, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	checkNotificationRows(t, conn, "1", "1")
}

func TestNotificationRetentionIndexes(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range []string{
		"CREATE TEMPORARY TABLE notification_probe LIKE sys_notification",
		`INSERT INTO notification_probe(id,title,content,audience_type,status,expire_at,publish_at,updated_at)
		WITH RECURSIVE d(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM d WHERE n<99),
		seq AS (SELECT 100*a.n+b.n+1 AS id FROM d a CROSS JOIN d b)
		SELECT id,'a','a','ALL',IF(id>9000,'offline','published'),IF(id<=15,NOW()-INTERVAL 10 DAY,NULL),
		NOW()-INTERVAL 30 DAY,IF(id>9990,NOW()-INTERVAL 10 DAY,NOW()) FROM seq`,
		"ANALYZE TABLE notification_probe",
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for query, index := range map[string]string{expiredNotifications: "idx_notification_expire", offlineNotifications: "idx_notification_offline"} {
		before, after, ok := strings.Cut(query, "FROM sys_notification ")
		if !ok {
			t.Fatal("未定位到通知表，拒绝在临时表外执行查询")
		}
		explain := func(hint string) string {
			t.Helper()
			q := "EXPLAIN ANALYZE " + before + "FROM notification_probe " + hint + after
			var plan string
			if err := conn.QueryRowContext(ctx, q, 7, 100).Scan(&plan); err != nil {
				t.Fatal(err)
			}
			t.Log(plan)
			return plan
		}
		explain("IGNORE INDEX (idx_notification_expire,idx_notification_offline) ")
		plan := explain("")
		if !strings.Contains(plan, index) || strings.Contains(plan, "Sort:") {
			t.Fatalf("按保留期扫描应使用 %s 并免排序，实际计划 %s", index, plan)
		}
	}
}
