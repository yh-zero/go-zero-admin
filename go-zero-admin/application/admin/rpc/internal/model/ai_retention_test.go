package model

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/dbschema"
)

// 用另一个事务在候选扫描之后、写入开始之前提交更新，不依赖 sleep 调度。
type aiRetentionInterleave struct {
	sqlx.SqlConn
	between func()
}

func (c aiRetentionInterleave) TransactCtx(ctx context.Context, f func(context.Context, sqlx.Session) error) error {
	c.between()
	return c.SqlConn.TransactCtx(ctx, f)
}

func TestAiRetentionRollbackAndReservation(t *testing.T) {
	db, conn := retentionTestDB(t, "ai_call", "ai_thread")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	exec := func(q string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO ai_thread(id,app_id,app_version,owner_id,dept_id,title,session_id) VALUES (1,1,1,1,1,'旧问题','session')`)
	exec(`INSERT INTO ai_call(id,request_id,app_id,app_name,platform,thread_id,owner_id,dept_id,question,status,created_at)
 VALUES (1,'old',1,'测试','dify',1,1,1,'旧问题','succeeded',NOW()-INTERVAL 10 DAY)`)
	p := AiRetention{DB: conn, Days: 1, Batch: 2, Content: true}
	exec("CREATE TRIGGER rollback_ai BEFORE DELETE ON ai_thread FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='rollback'")
	_, err := p.Purge(ctx)
	var rejected *mysql.MySQLError
	if !errors.As(err, &rejected) || rejected.Number != 1644 || p.afterId != 0 {
		t.Fatalf("删除会话失败应回滚整批且不推进游标，错误 %v", err)
	}
	exec("DROP TRIGGER rollback_ai")
	p.DB = aiRetentionInterleave{conn, func() { exec("UPDATE schema_migrations SET dirty=1") }}
	if _, err := p.Purge(ctx); err == nil || p.afterId != 0 {
		t.Fatal("扫描后发生迁移，不能推进游标")
	}
	exec("UPDATE schema_migrations SET dirty=0")
	var ok bool
	if err := db.QueryRowContext(ctx, "SELECT thread_id=1 AND question='旧问题' FROM ai_call WHERE id=1").Scan(&ok); err != nil || !ok {
		t.Fatal("回滚后原消息未完整保留")
	}
	p.DB = aiRetentionInterleave{conn, func() {
		exec(`INSERT INTO ai_call(id,request_id,app_id,app_name,platform,thread_id,owner_id,dept_id,question,status)
 VALUES (2,'new',1,'测试','dify',1,1,1,'新问题','running')`)
	}}
	if n, err := p.Purge(ctx); err != nil || n != 1 {
		t.Fatalf("再次清理检查了 %d 条，错误 %v", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT t.title='新问题' AND t.session_id='session' AND c.status='running'
 FROM ai_thread t JOIN ai_call c ON c.thread_id=t.id WHERE t.id=1 AND c.id=2`).Scan(&ok); err != nil || !ok {
		t.Fatal("清理与新请求交错时不能移除会话或中断在途调用")
	}
}

func TestAiRetentionParallelAndIndexed(t *testing.T) {
	db, conn := retentionTestDB(t, "ai_call", "ai_thread")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for _, q := range []string{
		`INSERT INTO ai_thread(id,app_id,app_version,owner_id,dept_id,title) VALUES (1,1,1,1,1,'测试')`,
		`INSERT INTO ai_call(id,request_id,app_id,app_name,platform,thread_id,owner_id,dept_id,question,status,created_at)
 WITH RECURSIVE d(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM d WHERE n<99),
 seq AS (SELECT 100*a.n+b.n+1 AS id FROM d a CROSS JOIN d b)
 SELECT id,CONCAT('call-',id),1,'测试','dify',1,1,1,'问题','succeeded','2020-01-01' FROM seq`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	const sameSecond = "2020-01-01 00:00:00"
	var plan string
	err := db.QueryRowContext(ctx, "EXPLAIN ANALYZE "+aiRetentionPage+schemaGuard+
		" ORDER BY ai_call.created_at,id LIMIT ?", sameSecond, sameSecond, 9900, 1, 50).Scan(&plan)
	if err != nil || !strings.Contains(plan, "idx_call_created") || strings.Contains(plan, "Sort:") {
		t.Fatalf("跨批续查未按时间和主键索引执行，错误 %v，计划 %s", err, plan)
	}
	start := make(chan struct{})
	results := make(chan error, 4)
	for i := range cap(results) {
		go func() {
			p := AiRetention{DB: conn, Days: 1, Batch: 50, Content: i%2 == 0, after: sameSecond, afterId: 9900}
			<-start
			for {
				n, err := p.Purge(ctx)
				if err != nil || n < int64(p.Batch) {
					results <- err
					return
				}
			}
		}()
	}
	close(start)
	for range cap(results) {
		if err := <-results; err != nil {
			t.Errorf("多副本清理出错 %v", err)
		}
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ai_call WHERE id>9900 AND thread_id=0 AND app_id=0 AND question='' AND app_name=''").Scan(&count); err != nil || count != 100 {
		t.Fatalf("跨批清理结果 %d，期望 100，错误 %v", count, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ai_call WHERE id<=9900 AND thread_id=1 AND app_name='测试' AND question='问题'").Scan(&count); err != nil || count != 9900 {
		t.Fatalf("清理范围超出游标，错误 %v", err)
	}
}

func TestAiRetentionRejectsInvalidConfiguration(t *testing.T) {
	for _, policy := range []AiRetention{
		{Batch: 10}, {Days: -1, Batch: 10}, {Days: 365001, Batch: 1}, {Days: 1}, {Days: 1, Batch: MaxAiCleanupBatch + 1},
	} {
		if n, err := policy.Purge(t.Context()); err == nil || n != 0 {
			t.Fatal("无效配置不应触发 AI 清理")
		}
	}
}

func TestAiRetention(t *testing.T) {
	for _, contentFirst := range []bool{true, false} {
		name := "先清正文"
		if !contentFirst {
			name = "先清调用"
		}
		t.Run(name, func(t *testing.T) {
			db, conn := permissionTestDB(t)
			// 专用连接上的临时表采用实际表的结构与索引，测试不会扫描或清理共享库的历史数据。
			db.SetMaxOpenConns(1)
			ctx := t.Context()
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := db.ExecContext(ctx, q, args...); err != nil {
					t.Fatal(err)
				}
			}
			check := func(q string, want int) {
				t.Helper()
				var got int
				if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+q).Scan(&got); err != nil || got != want {
					t.Fatalf("条件 %s 匹配 %d 行，预期 %d 行，错误 %v", q, got, want, err)
				}
			}
			for _, table := range []string{"ai_thread", "ai_call"} {
				var name, ddl string
				if err := db.QueryRowContext(ctx, "SHOW CREATE TABLE "+table).Scan(&name, &ddl); err != nil {
					t.Fatal(err)
				}
				if name != table || !strings.HasPrefix(ddl, "CREATE TABLE ") {
					t.Fatal("无法确认 AI 测试表结构")
				}
				exec("CREATE TEMPORARY TABLE " + strings.TrimPrefix(ddl, "CREATE TABLE "))
			}
			exec("CREATE TEMPORARY TABLE schema_migrations(version BIGINT,dirty BOOLEAN)")
			exec("SET timestamp=UNIX_TIMESTAMP('2026-06-20 12:00:00')")
			exec("INSERT INTO schema_migrations VALUES (?,1)", dbschema.RequiredVersion)
			exec(`INSERT INTO ai_thread(id,app_id,app_version,owner_id,dept_id,title,session_id,updated_at) VALUES
 (1,10,1,1,1,'旧内容','active','2026-06-19'),(2,10,1,2,1,'断流','old','2026-06-10'),
 (3,10,1,3,2,'其他部门','other','2026-06-10'),(4,10,1,4,2,'边界','boundary','2026-06-13')`)
			exec(`INSERT INTO ai_call(id,request_id,app_id,app_name,platform,thread_id,owner_id,dept_id,question,answer,sources,status,tokens,latency_ms,error_code,created_at) VALUES
 (1,'one',10,'测试','dify',1,1,1,'旧内容','旧回答','[]','succeeded',10,123,'','2026-06-10'),
 (2,'two',10,'测试','dify',2,2,1,'断流','','','running',NULL,0,'','2026-06-10'),
 (3,'three',10,'测试','dify',3,3,2,'其他部门','','','failed',NULL,321,'upstream','2026-06-10'),
 (4,'four',10,'测试','dify',1,1,1,'新内容','','','running',NULL,0,'',NOW()),
 (5,'five',10,'测试','dify',4,4,2,'边界','保留','[]','succeeded',7,10,'',NOW()-INTERVAL 7 DAY)`)
			first := &AiRetention{DB: conn, Content: contentFirst, Days: 7, Batch: 2}
			second := &AiRetention{DB: conn, Content: !contentFirst, Days: 7, Batch: 2}
			batch := func(p *AiRetention, want int64) {
				t.Helper()
				if got, err := p.Purge(ctx); err != nil || got != want {
					t.Fatalf("检查 %d 条，预期 %d 条，错误 %v", got, want, err)
				}
			}
			batch(first, 0)
			check("ai_call WHERE app_name<>'' AND question<>''", 5)
			exec("UPDATE schema_migrations SET dirty=0")
			batch(first, 2)
			check("ai_call WHERE id=3 AND app_name<>'' AND thread_id>0", 1)
			batch(first, 1)
			batch(first, 0)
			if contentFirst {
				check("ai_call WHERE id<=3 AND thread_id=0 AND question='' AND answer='' AND sources='' AND app_name='测试'", 3)
				check("ai_thread WHERE id=1 AND title='新内容' AND session_id='active' AND updated_at='2026-06-19'", 1)
				check("ai_thread WHERE id IN (2,3)", 0)
			} else {
				check("ai_call WHERE id<=3 AND app_name='' AND platform='' AND latency_ms=0 AND error_code='' AND thread_id>0", 3)
				check("ai_call WHERE id=1 AND owner_id=1 AND dept_id=1 AND question='旧内容' AND answer='旧回答' AND tokens=10 AND status='succeeded'", 1)
				check("ai_thread", 4)
			}
			batch(second, 2)
			batch(second, 1)
			batch(second, 0)
			check(`ai_call WHERE id<=3 AND app_id=0 AND owner_id=0 AND dept_id=0 AND thread_id=0 AND tokens IS NULL
 AND status='' AND platform='' AND app_name='' AND question='' AND answer='' AND sources='' AND created_at='1000-01-01'`, 3)
			check("ai_call WHERE id=4 AND question='新内容' AND status='running' AND app_name='测试' AND thread_id=1", 1)
			check("ai_call WHERE id=5 AND question='边界' AND answer='保留' AND tokens=7 AND app_name='测试'", 1)
			check("ai_thread WHERE id IN (1,4)", 2)
			check("ai_thread WHERE id IN (2,3)", 0)
			restart := &AiRetention{DB: conn, Content: true, Days: 7, Batch: 2}
			batch(restart, 0)
			_, err := db.ExecContext(ctx, `INSERT INTO ai_call(request_id,app_id,app_name,platform,thread_id,owner_id,dept_id,status)
 VALUES ('one',10,'测试','dify',1,1,1,'running')`)
			var dup *mysql.MySQLError
			if !errors.As(err, &dup) || dup.Number != 1062 {
				t.Fatal("清理后的请求号应继续防重")
			}
		})
	}
}
