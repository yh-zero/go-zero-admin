package main

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"

	"go-zero-admin/pkg/dbschema"
)

func TestReleaseUpgradeMatchesFreshInstall(t *testing.T) {
	db, opts := newV100Database(t)
	fresh, _ := newSeedDatabase(t)
	runAction := func(action string, version int) {
		t.Helper()
		opts.action, opts.yes = action, action == "down"
		if err := run(t.Context(), opts); err != nil {
			t.Fatalf("%s 失败: %v", action, err)
		}
		assertVersion(t, db, version)
	}
	runAction("audit", 2)
	runAction("preflight", 2)
	runAction("up", 3)
	runAction("audit", 3)

	// 仅忽略自增计数器。历史 AI 表不在新库中，仍应留在升级库。
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME LIKE 'ai\\_%'", 19)
	tables, err := fresh.Query("SHOW TABLES")
	if err != nil {
		t.Fatal(err)
	}
	defer tables.Close()
	counter := regexp.MustCompile(" AUTO_INCREMENT=[0-9]+")
	definition := func(conn *sql.DB, table string) string {
		t.Helper()
		var name, ddl string
		if err := conn.QueryRow("SHOW CREATE TABLE `"+table+"`").Scan(&name, &ddl); err != nil {
			t.Fatal(err)
		}
		return counter.ReplaceAllString(ddl, "")
	}
	for tables.Next() {
		var table string
		if err := tables.Scan(&table); err != nil {
			t.Fatal(err)
		}
		if definition(db, table) != definition(fresh, table) {
			t.Errorf("升级库与新库的 %s 结构不同", table)
		}
	}
	if err := tables.Err(); err != nil {
		t.Fatal(err)
	}
	var other string
	if err := fresh.QueryRow("SELECT DATABASE()").Scan(&other); err != nil {
		t.Fatal(err)
	}
	for table, fields := range map[string]string{
		"sys_menu":       "id,parent_id,title,name,type,path,component,perm_code,icon,sort,visible,status",
		"sys_api":        "id,group_name,method,path,title",
		"sys_permission": "menu_id,api_id",
		"sys_role_menu":  "role_id,menu_id",
	} {
		left, right := "SELECT "+fields+" FROM "+table, "SELECT "+fields+" FROM "+other+"."+table
		var diff bool
		if err := db.QueryRow("SELECT EXISTS(" + left + " EXCEPT " + right + ") OR EXISTS(" + right + " EXCEPT " + left + ")").Scan(&diff); err != nil || diff {
			t.Errorf("升级库与新库的 %s 种子不同: %v", table, err)
		}
	}
	runAction("down", 2)
	runAction("audit", 2)
	runAction("up", 3)
	runAction("audit", 3)
}

func TestDevelopmentVersionCannotPassAsRelease(t *testing.T) {
	db, opts := newV100Database(t)
	opts.action, opts.yes, opts.version = "force", true, 3
	if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "ai_connection") {
		t.Fatalf("缺表时不得强制标记版本 3: %v", err)
	}
	assertVersion(t, db, 2)
	execFixture(t, db, "UPDATE schema_migrations SET version=3,dirty=1")
	if err := run(t.Context(), opts); err == nil {
		t.Fatal("缺表时不得移除 dirty")
	}
	assertDirtyVersion(t, db, 3)
	execFixture(t, db, "UPDATE schema_migrations SET dirty=0")
	for _, action := range []string{"up", "audit", "preflight", "down"} {
		opts.action = action
		if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "ai_connection") {
			t.Fatalf("%s 未识别同号旧开发库: %v", action, err)
		}
		assertVersion(t, db, 3)
	}
}

func TestReleasePreservesBusinessData(t *testing.T) {
	db, opts := newV100Database(t)
	// 9001472 不再被中间菜单占用，已有二开菜单及其授权必须完整保留。
	execFixture(t, db, `INSERT INTO sys_menu(id,title,name,type) VALUES (9001472,'自定义','custom',2);
INSERT INTO sys_role_menu(role_id,menu_id) VALUES(2,9001472);
INSERT INTO sys_audit_log(user_id,module,action,created_at) VALUES(1,'legacy','edit','2022-01-01 01:02:03');
INSERT INTO tenant_registry(slug,domain,compose_project,mysql_root_password,jwt_access_secret,app_jwt_access_secret,updated_at)
 VALUES ('legacy','legacy.example.test','gozero-t-legacy','','','','2022-01-01 01:02:03');
INSERT INTO ai_conversation(user_id,title) VALUES(1,'legacy')`)
	for range 2 {
		if err := run(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		assertVersion(t, db, dbschema.RequiredVersion)
	}
	for _, query := range []string{
		"SELECT COUNT(*) FROM sys_menu m JOIN sys_role_menu r ON r.menu_id=m.id WHERE m.id=9001472 AND m.name='custom' AND r.role_id=2",
		"SELECT COUNT(*) FROM sys_menu WHERE id=9001473 AND parent_id=9001470 AND visible=0",
		"SELECT COUNT(*) FROM sys_audit_log WHERE user_id=1 AND module='legacy' AND action='edit' AND created_at='2022-01-01 01:02:03' AND dept_id IS NULL",
		"SELECT COUNT(*) FROM tenant_registry WHERE slug='legacy' AND updated_at='2022-01-01 01:02:03' AND IS_UUID(instance_id) AND SUBSTRING(instance_id,15,1)='1'",
		"SELECT COUNT(*) FROM ai_conversation WHERE user_id=1 AND title='legacy'",
	} {
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil || n != 1 {
			t.Fatalf("升级后检查 %s 失败: %d %v", query, n, err)
		}
	}
	opts.action, opts.yes = "down", true
	for _, tc := range []struct{ add, undo string }{
		{"UPDATE sys_user SET failed_login_count=1 WHERE id=1", "UPDATE sys_user SET failed_login_count=0 WHERE id=1"},
		{"UPDATE sys_role SET read_data_scope='SELF' WHERE id=1", "UPDATE sys_role SET read_data_scope='INHERIT' WHERE id=1"},
		{"UPDATE sys_audit_log SET dept_id=1 WHERE module='legacy'", "UPDATE sys_audit_log SET dept_id=NULL WHERE module='legacy'"},
		{"INSERT INTO sys_notification(title,content,audience_type,publish_at) VALUES('通知','正文','ALL',NOW())", "DELETE FROM sys_notification WHERE title='通知'"},
		{"INSERT INTO sys_export_task(type,status,created_by,result_content) VALUES ('audit','succeeded',1,'csv')", "DELETE FROM sys_export_task WHERE created_by=1"},
		{"INSERT INTO sys_file_upload_intent(bucket,object_key,visibility,next_attempt_at) VALUES('test','pending','private',NOW())", "DELETE FROM sys_file_upload_intent WHERE object_key='pending'"},
		{"UPDATE tenant_registry SET instance_id='00000000-0000-4000-8000-000000000001' WHERE slug='legacy'", "UPDATE tenant_registry SET instance_id=UUID() WHERE slug='legacy'"},
	} {
		execFixture(t, db, tc.add)
		if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "拒绝回退") {
			t.Fatalf("未拒绝有损回退 %s: %v", tc.add, err)
		}
		assertVersion(t, db, dbschema.RequiredVersion)
		execFixture(t, db, tc.undo)
	}
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, 2)
}
