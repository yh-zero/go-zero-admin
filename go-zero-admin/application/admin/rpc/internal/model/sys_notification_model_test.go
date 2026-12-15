package model

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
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
	if !strings.Contains(conn.query, "UNION ALL") || strings.Count(conn.query, "FOR SHARE OF n") != 2 {
		t.Fatalf("全部已读须分别锁定直接受众和角色受众的通知：%s", conn.query)
	}
	want := []any{actor.UserId, actor.UserId, actor.DeptId, actor.UserId, "user:7", "dept:3"}
	if !slices.Equal(conn.args, want) {
		t.Fatalf("全部已读的受众参数不匹配：%v", conn.args)
	}
}

func TestNotificationRejectsExternalLink(t *testing.T) {
	m := &notificationModel{conn: &notificationSQL{}}
	_, err := m.Create(context.Background(), &adminpb.Actor{UserId: 1}, &NotificationRow{Title: "标题", Content: "内容", Level: "info", Link: "https://example.com", AudienceType: "ALL"})
	if err == nil {
		t.Fatal("外部链接必须拒绝，通知链接只能是站内路径")
	}
}
