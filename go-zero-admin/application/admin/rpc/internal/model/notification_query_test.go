package model

import (
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestNotificationQueryCountsAndScope(t *testing.T) {
	_, conn := notificationTestDB(t)
	for _, stmt := range []string{
		"INSERT INTO sys_role (id,name,code,status) VALUES (4,'管理','manager',1),(5,'停用','disabled',2)",
		"INSERT INTO casbin_rule (ptype,v0,v1,v2) VALUES ('g','user:7','manager','dept:3'),('g','user:7','disabled','*')",
		`INSERT INTO sys_notification (id,title,content,audience_type,audience_id,publish_at,expire_at,status) VALUES
(1,'全部','正文','ALL',0,NOW(),NULL,'published'),
(2,'本人','正文','USER',7,NOW(),NULL,'published'),
(3,'部门','正文','DEPT',3,NOW(),NULL,'published'),
(4,'角色','正文','ROLE',4,NOW(),NULL,'published'),
(5,'已停用角色','正文','ROLE',5,NOW(),NULL,'published'),
(6,'其他人','正文','USER',8,NOW(),NULL,'published'),
(7,'过期','正文','ALL',0,NOW()-INTERVAL 2 DAY,NOW()-INTERVAL 1 DAY,'published'),
(8,'未发布','正文','ALL',0,NOW()+INTERVAL 1 DAY,NULL,'published'),
(9,'下线','正文','ALL',0,NOW(),NULL,'offline')`,
		"INSERT INTO sys_notification_read (notification_id,user_id) VALUES (1,7),(2,8)",
	} {
		execNotificationSQL(t, conn, stmt)
	}
	counter := &accessReadCounter{SqlConn: conn}
	m := NewNotificationModel(counter)
	actor := &adminpb.Actor{UserId: 7, DeptId: 3}
	check := func(filter MyNotificationFilter, count int, total, unread int64, ids ...int64) {
		t.Helper()
		counter.queries = 0
		rows, gotTotal, gotUnread, err := m.ListForUser(t.Context(), actor, filter)
		if err != nil || gotTotal != total || gotUnread != unread || counter.queries != count || len(rows) != len(ids) {
			t.Fatalf("筛选 %+v 总数=%d 未读=%d SQL=%d 条目=%d 错误=%v", filter, gotTotal, gotUnread, counter.queries, len(rows), err)
		}
		for i, row := range rows {
			if row.Id != ids[i] || row.IsRead != (row.Id == 1) {
				t.Fatalf("第 %d 项 id=%d 已读=%t", i, row.Id, row.IsRead)
			}
		}
	}
	countOnly := MyNotificationFilter{UnreadCountOnly: true, Page: 2, PageSize: 1}
	check(countOnly, 1, 3, 3)
	check(MyNotificationFilter{}, 2, 4, 3, 4, 3, 2, 1)
	check(MyNotificationFilter{Page: 1, PageSize: 2}, 2, 4, 3, 4, 3)
	check(MyNotificationFilter{Page: 2, PageSize: 2}, 2, 4, 3, 2, 1)
	check(MyNotificationFilter{UnreadOnly: true, Page: 2, PageSize: 2}, 2, 3, 3, 2)
	// 页码乘以页长可能回绕到首页。越界时已知总数，不应再查询明细。
	const pastEnd = 1<<62 + 1
	check(MyNotificationFilter{Page: pastEnd, PageSize: 4}, 1, 4, 3)
	counter.queries = 0
	if rows, total, err := m.ListAdmin(t.Context(), "", pastEnd, 4); err != nil || total != 9 || len(rows) != 0 || counter.queries != 1 {
		t.Fatalf("管理端越界分页总数=%d 条目=%d SQL=%d 错误=%v", total, len(rows), counter.queries, err)
	}
	actor.DeptId = 2
	check(countOnly, 1, 1, 1)
	if err := m.MarkRead(t.Context(), actor, 0, true); err != nil {
		t.Fatal(err)
	}
	check(countOnly, 1, 0, 0)
	check(MyNotificationFilter{UnreadOnly: true}, 1, 0, 0)
	actor.DeptId = 3
	check(countOnly, 1, 2, 2)
	// 同一角色既有部门授权又有全局授权时，一条通知只匹配一次。
	execNotificationSQL(t, conn, "INSERT INTO casbin_rule (ptype,v0,v1,v2) VALUES ('g','user:7','manager','*')")
	check(countOnly, 1, 2, 2)
	check(MyNotificationFilter{UnreadOnly: true}, 2, 2, 2, 4, 3)
	actor.DeptId = 2
	check(MyNotificationFilter{UnreadOnly: true}, 2, 1, 1, 4)
	if err := m.MarkRead(t.Context(), actor, 4, false); err != nil {
		t.Fatal(err)
	}
	check(countOnly, 1, 0, 0)
	if _, _, _, err := m.ListForUser(t.Context(), nil, countOnly); err == nil {
		t.Fatal("未登录请求不能统计未读数")
	}
}

func TestNotificationAudienceReads(t *testing.T) {
	db, conn := notificationTestDB(t)
	execNotificationSQL(t, conn, "INSERT INTO sys_role (id,name,code) VALUES (4,'管理','manager')")
	execNotificationSQL(t, conn, "INSERT INTO casbin_rule (ptype,v0,v1,v2) VALUES ('g','user:7','manager','dept:2')")
	// 3 万条通知中半数发给角色，当前用户只能看到 30 条全员、4 条本人和 4 条角色通知。
	execNotificationSQL(t, conn, `INSERT INTO sys_notification (id,title,content,audience_type,audience_id,publish_at)
WITH RECURSIVE d(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM d WHERE n<99),
seq AS (SELECT 10000*a.n+100*b.n+c.n+1 AS id FROM d a CROSS JOIN d b CROSS JOIN d c WHERE a.n<3)
SELECT id,'n',REPEAT('a',300),CASE WHEN id%1000=0 THEN 'ALL' WHEN id%2=1 THEN 'ROLE' ELSE 'USER' END,
IF(id%1000=0,0,id%9000+1),NOW() FROM seq`)
	execNotificationSQL(t, conn, "INSERT INTO sys_notification_read (notification_id,user_id) SELECT 1000,id FROM sys_notification")
	execNotificationSQL(t, conn, "ANALYZE TABLE sys_notification,sys_notification_read")

	// 在同一连接上比较存储引擎读操作次数，避免使用依赖机器负载的耗时阈值。
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	s := sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))
	reads := func() int64 {
		t.Helper()
		var stats []struct {
			Name  string `db:"Variable_name"`
			Value int64  `db:"Value"`
		}
		if err := s.QueryRowsCtx(t.Context(), &stats, "SHOW SESSION STATUS LIKE 'Handler_read%'"); err != nil || len(stats) == 0 {
			t.Fatalf("无法读取会话统计 %v", err)
		}
		var sum int64
		for _, stat := range stats {
			sum += stat.Value
		}
		return sum
	}
	m := NewNotificationModel(s)
	actor := &adminpb.Actor{UserId: 7, DeptId: 2}
	for _, only := range []bool{true, false} {
		before := reads()
		rows, total, unread, err := m.ListForUser(t.Context(), actor, MyNotificationFilter{UnreadCountOnly: only})
		n := reads() - before
		t.Logf("仅未读计数=%t，存储引擎读操作 %d 次", only, n)
		if err != nil || unread != 37 || (only && (total != 37 || len(rows) != 0)) || (!only && (total != 38 || len(rows) != 20)) {
			t.Fatalf("总数=%d 未读=%d 条目=%d 错误=%v", total, unread, len(rows), err)
		}
		if n <= 0 || n >= 3000 {
			t.Fatalf("受众查询应只访问相关通知，实际读取 %d 次", n)
		}
	}
	before := reads()
	if err := m.MarkRead(t.Context(), actor, 0, true); err != nil {
		t.Fatal(err)
	}
	n := reads() - before
	t.Logf("全部已读，存储引擎读操作 %d 次", n)
	if n <= 0 || n >= 3000 {
		t.Errorf("全部已读不应扫描其他角色的通知，实际读取 %d 次", n)
	}
	var marked int
	if err := s.QueryRowCtx(t.Context(), &marked, "SELECT COUNT(*) FROM sys_notification_read WHERE user_id=?", actor.UserId); err != nil || marked != 38 {
		t.Fatalf("当前用户应仅标记 38 条可见通知，实际 %d，错误 %v", marked, err)
	}
}
