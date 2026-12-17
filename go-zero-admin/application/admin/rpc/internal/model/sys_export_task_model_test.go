package model

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type exportTaskSQL struct {
	sqlx.SqlConn
	query    string
	args     []any
	affected int64
}

func (s *exportTaskSQL) ExecCtx(_ context.Context, query string, args ...any) (sql.Result, error) {
	s.query = query
	s.args = args
	return fakeExportResult{affected: s.affected}, nil
}

type fakeExportResult struct{ affected int64 }

func (r fakeExportResult) LastInsertId() (int64, error) { return 1, nil }
func (r fakeExportResult) RowsAffected() (int64, error) { return r.affected, nil }

func TestExportTaskClaimIsConditional(t *testing.T) {
	conn := &exportTaskSQL{affected: 1}
	m := &exportTaskModel{conn: conn}
	claimed, err := m.Claim(context.Background(), 9, "claim-a")
	if err != nil || !claimed {
		t.Fatalf("claim failed: %v %v", claimed, err)
	}
	if !strings.Contains(conn.query, "status='running'") || !strings.Contains(conn.query, "status='pending'") {
		t.Fatalf("claim query is not conditional: %s", conn.query)
	}
	if !strings.Contains(conn.query, schemaGuard) {
		t.Fatal("领取未在同一条 SQL 复核库版本")
	}
	if len(conn.args) != 2 || conn.args[0] != "claim-a" || conn.args[1] != int64(9) {
		t.Fatalf("claim args mismatch: %v", conn.args)
	}
	conn.affected = 0
	claimed, err = m.Claim(context.Background(), 9, "claim-b")
	if err != nil || claimed {
		t.Fatalf("duplicate claim should be rejected: %v %v", claimed, err)
	}
}

func TestExportTaskReleaseIsConditional(t *testing.T) {
	conn := &exportTaskSQL{affected: 1}
	m := &exportTaskModel{conn: conn}
	if err := m.Release(t.Context(), 9, "claim-a"); err != nil {
		t.Fatal(err)
	}
	for _, clause := range []string{"status='pending'", "started_at=NULL", "completed_at=NULL", "claim_token=''", "WHERE id=? AND status='running' AND claim_token=? AND claim_token<>''"} {
		if !strings.Contains(conn.query, clause) {
			t.Fatalf("归还缺少条件或字段 %s", clause)
		}
	}
	if len(conn.args) != 2 || conn.args[0] != int64(9) || conn.args[1] != "claim-a" {
		t.Fatal("归还参数与领取记录不符")
	}
	conn.affected = 0
	if err := m.Release(t.Context(), 9, "claim-a"); !errors.Is(err, ErrExportClaimLost) {
		t.Fatalf("重复归还未被拒绝: %v", err)
	}
}

func TestExportTaskCompleteRejectsStaleState(t *testing.T) {
	conn := &exportTaskSQL{affected: 0}
	m := &exportTaskModel{conn: conn}
	if err := m.Complete(context.Background(), 9, "claim-a", "result.csv", "id\n", 1); err == nil {
		t.Fatal("任务状态已变化时不能标记完成")
	}
	if err := m.Fail(context.Background(), 9, "claim-a", "failed"); err == nil {
		t.Fatal("任务状态已变化时不能标记失败")
	}
}

func TestExportTaskFailTruncatesMessage(t *testing.T) {
	conn := &exportTaskSQL{affected: 1}
	m := &exportTaskModel{conn: conn}
	if err := m.Fail(context.Background(), 9, "claim-a", strings.Repeat("x", 600)); err != nil {
		t.Fatal(err)
	}
	if len(conn.args) != 3 || conn.args[2] != "claim-a" || len(conn.args[0].(string)) != 512 {
		t.Fatalf("失败信息未限制到字段长度: %v", conn.args)
	}
}

func TestExportTaskFailKeepsUTF8(t *testing.T) {
	conn := &exportTaskSQL{affected: 1}
	m := &exportTaskModel{conn: conn}
	if err := m.Fail(context.Background(), 9, "claim-a", strings.Repeat("错误", 300)); err != nil {
		t.Fatal(err)
	}
	message := conn.args[0].(string)
	if len(message) > 512 || !utf8.ValidString(message) {
		t.Fatalf("失败信息不是合法 UTF-8 或超过字段长度: %d", len(message))
	}
}
