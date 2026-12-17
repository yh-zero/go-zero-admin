package model

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type auditTestCache struct{ cache.Cache }

func (auditTestCache) DelCtx(context.Context, ...string) error { return nil }

func TestAuditLogWhereValidationAndEscaping(t *testing.T) {
	where, args, err := auditLogWhere(AuditLogListFilter{Username: "admin", Method: "GET", Path: "100%!_%", StartTime: 10, EndTime: 20, MinDurationMs: 5, MaxDurationMs: 50})
	if err != nil || !strings.Contains(where, "path LIKE ? ESCAPE '!'") {
		t.Fatalf("unexpected where: %s %v", where, err)
	}
	if args[2] != "%"+auditPathEscaper.Replace("100%!_%")+"%" {
		t.Fatalf("path wildcard was not escaped: %v", args)
	}
	for _, filter := range []AuditLogListFilter{{StartTime: 20, EndTime: 10}, {MinDurationMs: 50, MaxDurationMs: 5}, {StartTime: -1}} {
		if _, _, err := auditLogWhere(filter); err != ErrInvalidAuditFilter {
			t.Fatalf("expected invalid filter: %+v", filter)
		}
	}
}

func TestWalkLoginHistory(t *testing.T) {
	db, conn := permissionTestDB(t)
	// 在同一连接上创建临时表并写入夹具，后续只读事务沿用该连接。
	db.SetMaxOpenConns(1)
	ctx := t.Context()
	const end = 1700000000
	const start = end - 30*86400
	err := conn.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		if _, err := s.ExecCtx(ctx, `CREATE TEMPORARY TABLE sys_audit_log (
			id BIGINT PRIMARY KEY, user_id BIGINT, module VARCHAR(64), action VARCHAR(64),
			ip VARCHAR(64), user_agent VARCHAR(512), created_at DATETIME,
			KEY idx_user_module_action_created (user_id,module,action,created_at))`); err != nil {
			return err
		}
		// 同一秒的记录跨批次，最早事件的主键反而最大，不能仅按时间或主键翻页。
		if _, err := s.ExecCtx(ctx, `INSERT INTO sys_audit_log
			WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<512)
			SELECT n,5,'security','login_success',n,'Windows Firefox/1',FROM_UNIXTIME(?) FROM seq`, end); err != nil {
			return err
		}
		_, err := s.ExecCtx(ctx, `INSERT INTO sys_audit_log VALUES
			(513,6,'security','login_success','','',FROM_UNIXTIME(?)),
			(514,5,'other','login_success','','',FROM_UNIXTIME(?)),
			(515,5,'security','login_failed','','',FROM_UNIXTIME(?)),
			(516,5,'security','login_success','','',FROM_UNIXTIME(?)),
			(517,5,'security','login_success','','',FROM_UNIXTIME(?)),
			(518,5,'security','login_success','0','Linux Chrome/1',FROM_UNIXTIME(?))`,
			end, end, end, end+1, start-1, start)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	audit := &customSysAuditLogModel{&defaultSysAuditLogModel{CachedConn: sqlc.NewConnWithCache(conn, auditTestCache{})}}
	filter := AuditLogListFilter{UserId: 5, Module: "security", Action: "login_success", StartTime: start, EndTime: end}
	for _, stop := range []int{1, 257, 0} {
		seen := 0
		err := audit.WalkLoginHistory(ctx, filter, func(ip, agent string) bool {
			want := "Windows Firefox/1"
			if seen == 512 {
				want = "Linux Chrome/1"
			}
			if ip != strconv.Itoa(512-seen) || agent != want {
				t.Fatalf("第 %d 条历史记录顺序或筛选错误", seen+1)
			}
			seen++
			return seen != stop
		})
		if err != nil || (stop == 0 && seen != 513) || (stop > 0 && seen != stop) {
			t.Fatalf("停止位置 %d，实际遍历 %d 条，错误 %v", stop, seen, err)
		}
	}
}

func TestAuditFiltersAndRetention(t *testing.T) {
	dsn := os.Getenv("GOZERO_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	username := "audit-enhance-" + time.Now().Format("20060102150405.000000000")
	old := time.Now().Add(-72 * time.Hour)
	recent := time.Now().Add(-time.Hour)
	insert := func(method, path, ip string, duration int, created time.Time) {
		_, err := db.ExecContext(t.Context(), "INSERT INTO sys_audit_log (username,module,action,method,path,result,error_msg,ip,user_agent,duration_ms,created_at) VALUES (?,?,?,?,?,1,'',?,'test',?,?)", username, "sys/test", "read", method, path, ip, duration, created)
		if err != nil {
			t.Fatal(err)
		}
	}
	insert("GET", "/v1/sys/test/item", "127.0.0.1", 20, old)
	insert("POST", "/v1/sys/test/item", "127.0.0.2", 200, recent)
	t.Cleanup(func() { _, _ = db.Exec("DELETE FROM sys_audit_log WHERE username=?", username) })
	conn := sqlx.NewSqlConnFromDB(db)
	m := &customSysAuditLogModel{defaultSysAuditLogModel: &defaultSysAuditLogModel{CachedConn: sqlc.NewConnWithCache(conn, auditTestCache{})}}
	rows, total, err := m.ListAuditLogPage(t.Context(), AuditLogListFilter{
		Username: username, Method: "POST", Path: "/test/", IP: "127.0.0.2",
		StartTime: recent.Add(-time.Minute).Unix(), EndTime: recent.Add(time.Minute).Unix(), MinDurationMs: 100, MaxDurationMs: 300,
	}, 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].Method != "POST" {
		t.Fatalf("unexpected filtered result: rows=%v total=%d err=%v", rows, total, err)
	}
	cutoff := old.Add(time.Minute).Unix()
	_, expectedDeleted, err := m.ListAuditLogPage(t.Context(), AuditLogListFilter{EndTime: cutoff - 1}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := m.PurgeBefore(t.Context(), cutoff, 10)
	if err != nil || deleted != expectedDeleted {
		t.Fatalf("unexpected retention delete: got=%d want=%d err=%v", deleted, expectedDeleted, err)
	}
	_, total, err = m.ListAuditLogPage(t.Context(), AuditLogListFilter{Username: username}, 1, 20)
	if err != nil || total != 1 {
		t.Fatalf("retention deleted wrong rows: total=%d err=%v", total, err)
	}
}
