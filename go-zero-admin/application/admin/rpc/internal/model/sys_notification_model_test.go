package model

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
)

type notificationSQL struct {
	sqlx.SqlConn
	query string
	args  []any
}

func (s *notificationSQL) ExecCtx(_ context.Context, query string, args ...any) (sql.Result, error) {
	s.query = query
	s.args = args
	return fakeExportResult{affected: 1}, nil
}

func TestNotificationAudienceAndMarkAll(t *testing.T) {
	conn := &notificationSQL{}
	m := &notificationModel{conn: conn}
	actor := &adminpb.Actor{UserId: 7, DeptId: 3}
	if err := m.MarkRead(context.Background(), actor, 0, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(conn.query, "INSERT IGNORE INTO sys_notification_read") || !strings.Contains(conn.query, "SELECT n.id") {
		t.Fatalf("mark all is not a set operation: %s", conn.query)
	}
	if !strings.Contains(conn.query, "casbin_rule") || !strings.Contains(conn.query, "publish_at") {
		t.Fatalf("audience filter missing role or publish conditions: %s", conn.query)
	}
	if len(conn.args) != 5 || conn.args[0] != int64(7) {
		t.Fatalf("mark all args mismatch: %v", conn.args)
	}
}

func TestNotificationRejectsExternalLink(t *testing.T) {
	m := &notificationModel{conn: &notificationSQL{}}
	_, err := m.Create(context.Background(), &adminpb.Actor{UserId: 1}, &NotificationRow{Title: "标题", Content: "内容", Level: "info", Link: "https://example.com", AudienceType: "ALL"})
	if err == nil {
		t.Fatal("外部链接必须拒绝，通知链接只能是站内路径")
	}
}
