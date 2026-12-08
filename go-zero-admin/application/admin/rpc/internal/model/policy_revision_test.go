package model

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestPolicyWriterLocksRevisionBeforeReadingBusinessState(t *testing.T) {
	_, conn := permissionTestDB(t)
	rollback := errors.New("撤销本次测试版本")
	err := conn.TransactCtx(t.Context(), withPolicyRevision(func(ctx context.Context, _ sqlx.Session) error {
		// 第二条连接模拟另一笔策略写入，第一笔进入业务回调时必须已持有版本行。
		err := conn.TransactCtx(ctx, func(ctx context.Context, other sqlx.Session) error {
			var revision int64
			return other.QueryRowCtx(ctx, &revision, "SELECT revision FROM sys_policy_state WHERE id=1 FOR UPDATE NOWAIT")
		})
		var lockErr *mysql.MySQLError
		if !errors.As(err, &lockErr) || lockErr.Number != 3572 {
			t.Errorf("读取业务状态前版本行应已被独占: %v", err)
		}
		return rollback
	}))
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func TestPolicyRevisionAndRuleSnapshot(t *testing.T) {
	db, conn := permissionTestDB(t)
	// 只在这一条连接中遮蔽规则表和版本行，不干扰其他测试同时读取的快照。
	db.SetMaxOpenConns(1)
	ctx := t.Context()
	for _, statement := range []string{
		"CREATE TEMPORARY TABLE sys_policy_state(id BIGINT PRIMARY KEY, revision BIGINT NOT NULL)",
		"CREATE TEMPORARY TABLE casbin_rule(id BIGINT PRIMARY KEY,ptype VARCHAR(8),v0 VARCHAR(128),v1 VARCHAR(128),v2 VARCHAR(255),v3 VARCHAR(64),v4 VARCHAR(64),v5 VARCHAR(64))",
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	saveGrant := withPolicyRevision(func(ctx context.Context, s sqlx.Session) error {
		_, err := s.ExecCtx(ctx, "INSERT INTO casbin_rule VALUES (1,'p','user:1','*','/report','GET','','')")
		return err
	})
	if err := conn.TransactCtx(ctx, saveGrant); err == nil {
		t.Fatal("缺少版本行时没有回滚授权")
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO sys_policy_state VALUES(1,5)"); err != nil {
		t.Fatal(err)
	}
	if err := conn.TransactCtx(ctx, saveGrant); err != nil {
		t.Fatal(err)
	}
	m := &customCasbinRuleModel{&defaultCasbinRuleModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	revision, rules, err := m.ReadPolicySnapshot(ctx)
	if err != nil || revision != 6 || len(rules) != 1 || rules[0].V0 != "user:1" {
		t.Fatalf("规则与已提交版本不匹配: %d %v %v", revision, rules, err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO casbin_rule VALUES (2,'invalid','','','','','','')"); err != nil {
		t.Fatal(err)
	}
	_, _, err = m.ReadPolicySnapshot(ctx)
	if err == nil || !strings.Contains(err.Error(), "casbin_rule.id=2") {
		t.Fatalf("无效的非活动行也应终止快照并记录主键: %v", err)
	}
}
