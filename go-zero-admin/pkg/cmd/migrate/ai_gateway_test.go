package main

import (
	"strings"
	"testing"

	"go-zero-admin/pkg/dbschema"
)

func TestAIUpgradePreservesHistoryAndReplacesOnlyDefaultGrants(t *testing.T) {
	db, opts := newSeedDatabase(t)
	ctx := t.Context()
	expectCount := func(query string, expected int) {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil || n != expected {
			t.Fatalf("%s 预期 %d，实际 %d，错误 %v", query, expected, n, err)
		}
	}
	checkGateway := func() {
		t.Helper()
		assertVersion(t, db, dbschema.RequiredVersion)
		audit := opts
		audit.action = "audit"
		if err := run(ctx, audit); err != nil {
			t.Fatal(err)
		}
		expectCount("SELECT COUNT(*) FROM sys_api WHERE group_name='sys/ai'", 18)
		expectCount("SELECT COUNT(*) FROM sys_menu WHERE parent_id=9001400 AND type=2 AND status=1 AND visible=1 AND name=component", 3)
		expectCount("SELECT COUNT(*) FROM sys_menu WHERE perm_code LIKE 'sys:ai:%'", 0)
		expectCount(`SELECT COUNT(*) FROM sys_api a JOIN sys_permission p ON p.api_id=a.id
 JOIN sys_menu m ON p.menu_id=m.id JOIN sys_role_menu r ON r.menu_id=m.id
 WHERE a.group_name='sys/ai' AND m.type=3 AND m.perm_code LIKE 'ai:%' AND r.role_id=1`, 18)
		expectCount(`SELECT COUNT(*) FROM sys_role_menu r JOIN sys_menu m ON r.menu_id=m.id
 WHERE (m.path LIKE '/ai%' OR m.perm_code LIKE 'ai:%') AND r.role_id<>1`, 0)
	}

	checkGateway()
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME LIKE 'ai\\_%'", 5)
	opts.action, opts.yes = "down", true
	if err := run(ctx, opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, 2)
	execFixture(t, db, `INSERT INTO ai_conversation(user_id,title) VALUES(1,'legacy');
 UPDATE ai_usage_policy SET daily_request_limit=123 WHERE owner_id=0`)

	opts.action = "up"
	for _, tc := range []struct{ prepare, undo, want string }{
		{"CREATE TABLE ai_call (id bigint)", "DROP TABLE ai_call", "新增表"},
		{"UPDATE sys_menu SET name='custom' WHERE id=9001300", "UPDATE sys_menu SET name='system' WHERE id=9001300", "sys_menu.id=9001300"},
		{"INSERT INTO sys_permission(menu_id,api_id) VALUES(9001302,89)", "DELETE FROM sys_permission WHERE menu_id=9001302 AND api_id=89", "sys_permission.api_id=89"},
		{"ALTER TABLE sys_user ADD COLUMN locked_until DATETIME", "ALTER TABLE sys_user DROP COLUMN locked_until", "新增表"},
		{"INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES('p','scope_all','*','/v1/sys/user/*','POST')", "DELETE FROM casbin_rule WHERE v2='/v1/sys/user/*'", "casbin_rule.id="},
		{"INSERT INTO sys_menu(id,name,title,type) VALUES(9001501,'custom','custom',2)", "DELETE FROM sys_menu WHERE id=9001501", "sys_menu.id=9001501"},
		{"INSERT INTO sys_api(id,group_name,method,path) VALUES(213,'custom','GET','/custom')", "DELETE FROM sys_api WHERE id=213", "sys_api.id=213"},
		{"INSERT INTO sys_permission(menu_id,api_id) VALUES(9001403,95)", "DELETE FROM sys_permission WHERE menu_id=9001403 AND api_id=95", "sys_permission.api_id=95"},
		{"UPDATE sys_menu SET status=2 WHERE id=9001403", "UPDATE sys_menu SET status=1 WHERE id=9001403", "sys_menu.id=9001403"},
		{"INSERT INTO sys_api(id,group_name,method,path) VALUES(201,'custom','GET','/custom')", "DELETE FROM sys_api WHERE id=201", "sys_api.id=201"},
		{"INSERT INTO sys_role_menu(role_id,menu_id) VALUES(2,9001403)", "DELETE FROM sys_role_menu WHERE role_id=2 AND menu_id=9001403", "sys_role_menu.menu_id=9001403"},
		{"INSERT INTO sys_permission(menu_id,api_id) VALUES(9001301,95)", "DELETE FROM sys_permission WHERE menu_id=9001301 AND api_id=95", "sys_permission.api_id=95"},
		{"INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES('p','scope_all','*','/v1/sys/:module/*','GET')", "DELETE FROM casbin_rule WHERE v2='/v1/sys/:module/*'", "casbin_rule.id="},
	} {
		execFixture(t, db, tc.prepare)
		if err := run(ctx, opts); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("未拦截 %s，错误 %v", tc.want, err)
		}
		assertVersion(t, db, 2)
		execFixture(t, db, tc.undo)
	}
	if err := run(ctx, opts); err != nil {
		t.Fatal(err)
	}
	checkGateway()
	expectCount("SELECT COUNT(*) FROM ai_conversation WHERE user_id=1 AND title='legacy'", 1)
	expectCount("SELECT COUNT(*) FROM ai_usage_policy WHERE owner_id=0 AND daily_request_limit=123", 1)
	expectCount("SELECT COUNT(*) FROM ai_thread", 0)
	expectCount("SELECT COUNT(*) FROM ai_app_role", 0)
	execFixture(t, db, "INSERT INTO ai_app(name,connection_name,platform,kind) VALUES('test','demo','dify','chat')")
	opts.action = "down"
	if err := run(ctx, opts); err == nil || !strings.Contains(err.Error(), "拒绝回退") {
		t.Fatalf("未阻止丢失新版 AI 应用数据: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	expectCount("SELECT COUNT(*) FROM ai_app WHERE name='test' AND version=1 AND enabled=0", 1)
}
