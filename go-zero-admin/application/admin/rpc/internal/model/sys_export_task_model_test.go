package model

import (
	"context"
	"database/sql"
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
	claimed, err := m.Claim(context.Background(), 9)
	if err != nil || !claimed {
		t.Fatalf("claim failed: %v %v", claimed, err)
	}
	if !strings.Contains(conn.query, "status='running'") || !strings.Contains(conn.query, "status='pending'") {
		t.Fatalf("claim query is not conditional: %s", conn.query)
	}
	if len(conn.args) != 1 || conn.args[0] != int64(9) {
		t.Fatalf("claim args mismatch: %v", conn.args)
	}
	conn.affected = 0
	claimed, err = m.Claim(context.Background(), 9)
	if err != nil || claimed {
		t.Fatalf("duplicate claim should be rejected: %v %v", claimed, err)
	}
}

func TestExportTaskCompleteRejectsStaleState(t *testing.T) {
	conn := &exportTaskSQL{affected: 0}
	m := &exportTaskModel{conn: conn}
	if err := m.Complete(context.Background(), 9, "result.csv", "id\n", 1); err == nil {
		t.Fatal("任务状态已变化时不能标记完成")
	}
	if err := m.Fail(context.Background(), 9, "failed"); err == nil {
		t.Fatal("任务状态已变化时不能标记失败")
	}
}

func TestExportTaskFailTruncatesMessage(t *testing.T) {
	conn := &exportTaskSQL{affected: 1}
	m := &exportTaskModel{conn: conn}
	if err := m.Fail(context.Background(), 9, strings.Repeat("x", 600)); err != nil {
		t.Fatal(err)
	}
	if len(conn.args) != 2 || len(conn.args[0].(string)) != 512 {
		t.Fatalf("失败信息未限制到字段长度: %v", conn.args)
	}
}

func TestExportTaskFailKeepsUTF8(t *testing.T) {
	conn := &exportTaskSQL{affected: 1}
	m := &exportTaskModel{conn: conn}
	if err := m.Fail(context.Background(), 9, strings.Repeat("错误", 300)); err != nil {
		t.Fatal(err)
	}
	message := conn.args[0].(string)
	if len(message) > 512 || !utf8.ValidString(message) {
		t.Fatalf("失败信息不是合法 UTF-8 或超过字段长度: %d", len(message))
	}
}
