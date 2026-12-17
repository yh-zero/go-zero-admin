package model

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"go-zero-admin/pkg/dbschema"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestCleanupRequiresReadySchema(t *testing.T) {
	dsn := os.Getenv("GOZERO_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 同一个连接上用临时表遮蔽实际表，不改动真实的版本标记或业务数据。
	err = sqlx.NewSqlConnFromDB(db).TransactCtx(t.Context(), func(ctx context.Context, session sqlx.Session) error {
		conn := sqlx.NewSqlConnFromSession(session)
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := session.ExecCtx(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec("CREATE TEMPORARY TABLE schema_migrations (version BIGINT, dirty BOOLEAN)")
		exec("CREATE TEMPORARY TABLE sys_audit_log (id BIGINT PRIMARY KEY, created_at DATETIME)")
		exec("CREATE TEMPORARY TABLE sys_export_task (id BIGINT PRIMARY KEY, status VARCHAR(16), completed_at DATETIME, claim_token VARCHAR(64), started_at DATETIME, error VARCHAR(50))")
		exec("INSERT INTO sys_audit_log VALUES (1,NOW()-INTERVAL 3 DAY)")
		exec("INSERT INTO sys_export_task(id,status,completed_at) VALUES (1,'succeeded',NOW()-INTERVAL 3 DAY),(2,'pending',NULL)")
		audit := &customSysAuditLogModel{defaultSysAuditLogModel: &defaultSysAuditLogModel{CachedConn: sqlc.NewConnWithCache(conn, auditTestCache{})}}
		exports := NewExportTaskModel(conn, 1)
		check := func(state string, want int64) {
			t.Helper()
			ok, err := exports.Claim(ctx, 2, "probe")
			if err != nil || ok != (want == 1) {
				t.Fatalf("%s 导出领取=%v: %v", state, ok, err)
			}
			n, err := audit.PurgeBefore(ctx, time.Now().Add(-24*time.Hour).Unix(), 10)
			if err != nil || n != want {
				t.Fatalf("%s 审计清理 %d 行，预期 %d：%v", state, n, want, err)
			}
			n, err = exports.PurgeExpired(ctx, 10)
			if err != nil || n != want {
				t.Fatalf("%s 导出清理 %d 行，预期 %d：%v", state, n, want, err)
			}
		}
		check("无版本记录", 0)
		exec("INSERT INTO schema_migrations VALUES (?,0)", dbschema.RequiredVersion-1)
		check("版本过低", 0)
		exec("INSERT INTO schema_migrations VALUES (?,0)", dbschema.RequiredVersion)
		check("多条版本记录", 0)
		exec("DELETE FROM schema_migrations WHERE version=?", dbschema.RequiredVersion-1)
		exec("UPDATE schema_migrations SET dirty=1")
		check("迁移中", 0)
		exec("UPDATE schema_migrations SET version=?,dirty=0", dbschema.RequiredVersion+1)
		check("版本过高", 0)
		exec("UPDATE schema_migrations SET version=?", dbschema.RequiredVersion)
		check("已就绪", 1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
