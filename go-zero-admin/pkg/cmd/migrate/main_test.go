package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

func TestPositionalActionBeforeFlags(t *testing.T) {
	action, args, err := splitAction([]string{"down", "-yes"})
	if err != nil || action != "down" || len(args) != 1 || args[0] != "-yes" {
		t.Fatalf("位置参数解析错误: action=%s args=%v err=%v", action, args, err)
	}
	action, args, err = splitAction([]string{"-f", "custom.yaml", "force", "-version", "2", "-yes"})
	if err != nil || action != "force" || len(args) != 5 {
		t.Fatalf("混合参数解析错误: action=%s args=%v err=%v", action, args, err)
	}
}

func TestActionFlagValueIsNotPositional(t *testing.T) {
	for _, args := range [][]string{{"-action", "down", "-yes"}, {"-action", "force", "-version", "2", "-yes"}, {"-f", "up", "status"}} {
		action, remaining, err := splitAction(args)
		if err != nil {
			t.Fatal(err)
		}
		if len(args) == 3 && args[0] == "-f" && action != "status" {
			t.Fatalf("位置动作解析错误: action=%s", action)
		}
		if args[0] == "-action" && action != "" {
			t.Fatalf("-action 的值被误识别为位置参数: action=%s", action)
		}
		if len(remaining) != len(args)-1 && action != "" {
			t.Fatalf("位置参数移除错误: %v", remaining)
		}
	}
}

func TestDataSourceEnvOverride(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "migrate.yaml")
	if err := os.WriteFile(configFile, []byte("Mysql:\n  DataSource: config-dsn\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MYSQL_DATASOURCE", "env-dsn")
	dsn, err := loadDataSource(configFile)
	if err != nil || dsn != "env-dsn" {
		t.Fatalf("环境变量未覆盖配置: dsn=%s err=%v", dsn, err)
	}
	t.Setenv("MYSQL_DATASOURCE", "")
	dsn, err = loadDataSource(configFile)
	if err != nil || dsn != "config-dsn" {
		t.Fatalf("配置文件默认值错误: dsn=%s err=%v", dsn, err)
	}
}

func TestMigrationURLs(t *testing.T) {
	if got := mysqlURL("root:123456@tcp(mysql:3306)/gozero_admin"); got != "mysql://root:123456@tcp(mysql:3306)/gozero_admin" {
		t.Fatalf("mysql URL mismatch: %s", got)
	}
	if got := fileURL("data/db/migrations"); got != "file://data/db/migrations" {
		t.Fatalf("file URL mismatch: %s", got)
	}
}

func TestMigrationBaselineAndFutureUpgrade(t *testing.T) {
	db, configFile, dbName := newMigrationTestDB(t, "gozero_migrate_test")
	initSQL, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "db", "init", "mysql-all.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	baseDir := filepath.Join("..", "..", "..", "data", "db", "migrations")
	opts := options{configFile: configFile, dir: baseDir, steps: 1}
	ctx := context.Background()
	opts.action = "up"
	if err := run(ctx, opts); err != nil {
		t.Fatalf("新库基线迁移失败: %v", err)
	}
	assertVersion(t, db, 7)

	futureDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(futureDir, "000002_baseline.down.sql"), []byte("-- baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(futureDir, "000003_account_security.down.sql"), []byte("-- account security baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"000004_permission_completeness.down.sql", "000005_notification_export.down.sql", "000006_task_center_menu.down.sql", "000007_delete_permission_check.down.sql"} {
		if err := os.WriteFile(filepath.Join(futureDir, name), []byte("-- current baseline\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(futureDir, "000008_future.up.sql"), []byte("CREATE TABLE migration_probe (id bigint PRIMARY KEY) ENGINE=InnoDB;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(futureDir, "000008_future.down.sql"), []byte("DROP TABLE IF EXISTS migration_probe;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts.dir = futureDir
	if err := run(ctx, opts); err != nil {
		t.Fatalf("未来版本迁移失败: %v", err)
	}
	assertVersion(t, db, 8)
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=? AND table_name='migration_probe'", dbName).Scan(&count); err != nil || count != 1 {
		t.Fatalf("未来迁移表未创建: %d %v", count, err)
	}
	opts.action = "down"
	if err := run(ctx, opts); err == nil {
		t.Fatal("未确认的 down 必须被拒绝")
	}
	opts.yes = true
	if err := run(ctx, opts); err != nil {
		t.Fatalf("未来版本回退失败: %v", err)
	}
	assertVersion(t, db, 7)
	if err := db.QueryRow("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=? AND table_name='migration_probe'", dbName).Scan(&count); err != nil || count != 0 {
		t.Fatalf("未来迁移表未回退: %d %v", count, err)
	}
	opts.action = "up"
	opts.yes = false
	if err := run(ctx, opts); err != nil {
		t.Fatalf("未来版本再次升级失败: %v", err)
	}
	assertVersion(t, db, 8)
	opts.action = "force"
	opts.version = 7
	if err := run(ctx, opts); err == nil {
		t.Fatal("未确认的 force 必须被拒绝")
	}
	opts.yes = true
	if err := run(ctx, opts); err != nil {
		t.Fatalf("force 修复版本失败: %v", err)
	}
	assertVersion(t, db, 7)
	opts.action = "status"
	if err := run(ctx, opts); err != nil {
		t.Fatalf("读取迁移状态失败: %v", err)
	}

	if err := os.WriteFile(filepath.Join(futureDir, "000008_future.up.sql"), []byte("THIS IS NOT VALID SQL;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts.action = "up"
	opts.yes = false
	if err := run(ctx, opts); err == nil {
		t.Fatal("故意损坏的迁移必须失败")
	}
	assertDirtyVersion(t, db, 8)
	opts.action = "force"
	opts.version = 7
	opts.yes = true
	if err := run(ctx, opts); err != nil {
		t.Fatalf("dirty 状态修复失败: %v", err)
	}
	assertVersion(t, db, 7)
}

func withoutDatabaseSelection(sqlText string) string {
	lines := strings.Split(sqlText, "\n")
	kept := lines[:0]
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "CREATE DATABASE") || strings.HasPrefix(trimmed, "USE ") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func newMigrationTestDB(t *testing.T, prefix string) (*sql.DB, string, string) {
	t.Helper()
	t.Setenv("MYSQL_DATASOURCE", "")
	rootDSN := os.Getenv("GOZERO_MIGRATE_TEST_DSN")
	if rootDSN == "" {
		t.Skip("需要隔离的 GOZERO_MIGRATE_TEST_DSN")
	}
	rootConfig, err := mysqlDriver.ParseDSN(rootDSN)
	if err != nil {
		t.Fatal(err)
	}
	dbName := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	rootConfig.DBName = ""
	root, err := sql.Open("mysql", rootConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.Exec("CREATE DATABASE " + dbName + " CHARACTER SET utf8mb4 COLLATE=utf8mb4_0900_ai_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = root.Exec("DROP DATABASE IF EXISTS " + dbName) })
	testConfig := *rootConfig
	testConfig.DBName = dbName
	testConfig.MultiStatements = true
	db, err := sql.Open("mysql", testConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	configFile := filepath.Join(t.TempDir(), "migrate.yaml")
	if err := os.WriteFile(configFile, []byte("Mysql:\n  DataSource: "+strconv.Quote(testConfig.FormatDSN())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return db, configFile, dbName
}

func assertVersion(t *testing.T, db *sql.DB, expected int) {
	t.Helper()
	var version int
	var dirty bool
	if err := db.QueryRow("SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty); err != nil || version != expected || dirty {
		t.Fatalf("版本状态错误: version=%d dirty=%t err=%v", version, dirty, err)
	}
}

func assertDirtyVersion(t *testing.T, db *sql.DB, expected int) {
	t.Helper()
	var version int
	var dirty bool
	if err := db.QueryRow("SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty); err != nil || version != expected || !dirty {
		t.Fatalf("dirty 状态错误: version=%d dirty=%t err=%v", version, dirty, err)
	}
}

func TestAccountSecurityMigrationUpDown(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_migrate_security")
	schema := []string{
		"CREATE TABLE schema_migrations (version BIGINT PRIMARY KEY, dirty BOOLEAN NOT NULL)",
		"INSERT INTO schema_migrations VALUES (2,0)",
		"CREATE TABLE sys_user (id BIGINT UNSIGNED PRIMARY KEY, username VARCHAR(64), password_hash VARCHAR(128), status TINYINT, dept_id BIGINT UNSIGNED NULL, last_login_ip VARCHAR(64))",
		"CREATE TABLE sys_audit_log (id BIGINT UNSIGNED PRIMARY KEY, user_id BIGINT UNSIGNED NULL, module VARCHAR(64), action VARCHAR(64), created_at DATETIME)",
		"CREATE TABLE sys_menu (id BIGINT UNSIGNED PRIMARY KEY, parent_id BIGINT UNSIGNED, title VARCHAR(64), name VARCHAR(64), type TINYINT, path VARCHAR(255), component VARCHAR(255), perm_code VARCHAR(128), icon VARCHAR(64), sort INT, visible TINYINT, status TINYINT)",
		"CREATE TABLE sys_role_menu (role_id BIGINT UNSIGNED, menu_id BIGINT UNSIGNED, created_at DATETIME, PRIMARY KEY(role_id,menu_id))",
		"CREATE TABLE sys_api (id BIGINT UNSIGNED PRIMARY KEY, group_name VARCHAR(64), method VARCHAR(8), path VARCHAR(255), title VARCHAR(255))",
		"CREATE TABLE sys_permission (menu_id BIGINT UNSIGNED, api_id BIGINT UNSIGNED, PRIMARY KEY(menu_id,api_id))",
	}
	for _, statement := range schema {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("创建 version 2 测试结构失败: %v", err)
		}
	}
	securityDir := t.TempDir()
	for _, name := range []string{"000002_baseline.down.sql", "000003_account_security.up.sql", "000003_account_security.down.sql"} {
		content, readErr := os.ReadFile(filepath.Join("..", "..", "..", "data", "db", "migrations", name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if writeErr := os.WriteFile(filepath.Join(securityDir, name), content, 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	opts := options{configFile: configFile, dir: securityDir, action: "up", steps: 1}
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000003 升级失败: %v", err)
	}
	assertVersion(t, db, 3)
	assertMigrationObjectCount(t, db, "COLUMNS", "COLUMN_NAME='failed_login_count'", 1)
	assertMigrationObjectCount(t, db, "COLUMNS", "COLUMN_NAME='locked_until'", 1)
	assertMigrationObjectCount(t, db, "STATISTICS", "INDEX_NAME='idx_user_module_action_created'", 1)
	assertMigrationObjectCount(t, db, "STATISTICS", "INDEX_NAME='idx_locked_until'", 1)
	var count int
	for table, expected := range map[string]int{"sys_menu": 1, "sys_role_menu": 1, "sys_api": 4, "sys_permission": 3} {
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != expected {
			t.Fatalf("000003 权限数据错误: table=%s count=%d expected=%d err=%v", table, count, expected, err)
		}
	}
	opts.action = "down"
	opts.yes = true
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000003 回退失败: %v", err)
	}
	assertVersion(t, db, 2)
	assertMigrationObjectCount(t, db, "COLUMNS", "COLUMN_NAME='failed_login_count'", 0)
	assertMigrationObjectCount(t, db, "COLUMNS", "COLUMN_NAME='locked_until'", 0)
	assertMigrationObjectCount(t, db, "STATISTICS", "INDEX_NAME='idx_user_module_action_created'", 0)
	assertMigrationObjectCount(t, db, "STATISTICS", "INDEX_NAME='idx_locked_until'", 0)
	for table := range map[string]bool{"sys_menu": true, "sys_role_menu": true, "sys_api": true, "sys_permission": true} {
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("000003 回退权限数据未清理: table=%s count=%d err=%v", table, count, err)
		}
	}
	opts.action = "up"
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000003 回退后重新升级失败: %v", err)
	}
	assertVersion(t, db, 3)
}

func TestNotificationExportMigrationUpDown(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_migrate_notification")
	initSQL, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "db", "init", "mysql-all.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	opts := options{configFile: configFile, dir: filepath.Join("..", "..", "..", "data", "db", "migrations"), action: "down", steps: 3, yes: true}
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000005 回退失败: %v", err)
	}
	assertVersion(t, db, 4)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_notification'", 0)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_export_task'", 0)
	opts.action = "up"
	opts.steps = 1
	notificationDir := t.TempDir()
	for _, name := range []string{"000004_permission_completeness.down.sql", "000005_notification_export.up.sql", "000005_notification_export.down.sql"} {
		content, readErr := os.ReadFile(filepath.Join("..", "..", "..", "data", "db", "migrations", name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if writeErr := os.WriteFile(filepath.Join(notificationDir, name), content, 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	opts.dir = notificationDir
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000005 升级失败: %v", err)
	}
	assertVersion(t, db, 5)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_notification'", 1)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_notification_read'", 1)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_export_task'", 1)
	opts.action = "up"
	opts.yes = false
	opts.dir = filepath.Join("..", "..", "..", "data", "db", "migrations")
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000006 升级失败: %v", err)
	}
	assertVersion(t, db, 7)
	var parentID, visible, menuCount int
	if err := db.QueryRow("SELECT parent_id,visible FROM sys_menu WHERE id=9001473").Scan(&parentID, &visible); err != nil || parentID != 9001470 || visible != 0 {
		t.Fatalf("导出任务菜单未归入通知中心: parent=%d visible=%d err=%v", parentID, visible, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM sys_menu WHERE id=9001472").Scan(&menuCount); err != nil || menuCount != 0 {
		t.Fatalf("独立导出菜单未移除: %d %v", menuCount, err)
	}
	opts.action = "down"
	opts.steps = 2
	opts.yes = true
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000006 回退失败: %v", err)
	}
	assertVersion(t, db, 5)
	if err := db.QueryRow("SELECT COUNT(*) FROM sys_menu WHERE id=9001472").Scan(&menuCount); err != nil || menuCount != 1 {
		t.Fatalf("独立导出菜单未恢复: %d %v", menuCount, err)
	}
	opts.action = "up"
	opts.steps = 1
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000006 回退后重新升级失败: %v", err)
	}
	assertVersion(t, db, 7)
	opts.action = "up"
	opts.yes = false
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000007 升级失败: %v", err)
	}
	assertVersion(t, db, 7)
	if err := db.QueryRow("SELECT COUNT(*) FROM sys_menu WHERE id=9001463").Scan(&menuCount); err != nil || menuCount != 0 {
		t.Fatalf("权限诊断菜单未删除: %d %v", menuCount, err)
	}
	opts.action = "down"
	opts.yes = true
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000007 回退失败: %v", err)
	}
	assertVersion(t, db, 6)
	if err := db.QueryRow("SELECT COUNT(*) FROM sys_menu WHERE id=9001463").Scan(&menuCount); err != nil || menuCount != 1 {
		t.Fatalf("权限诊断菜单未恢复: %d %v", menuCount, err)
	}
	opts.action = "up"
	if err := run(context.Background(), opts); err != nil {
		t.Fatalf("000007 回退后重新升级失败: %v", err)
	}
	assertVersion(t, db, 7)
}

func assertMigrationObjectCount(t *testing.T, db *sql.DB, table, condition string, expected int) {
	t.Helper()
	var count int
	countExpression := "COUNT(*)"
	if table == "STATISTICS" {
		countExpression = "COUNT(DISTINCT INDEX_NAME)"
	}
	query := "SELECT " + countExpression + " FROM information_schema." + table + " WHERE TABLE_SCHEMA=DATABASE() AND " + condition
	if err := db.QueryRow(query).Scan(&count); err != nil || count != expected {
		t.Fatalf("迁移对象数量错误: table=%s condition=%s count=%d expected=%d err=%v", table, condition, count, expected, err)
	}
}
