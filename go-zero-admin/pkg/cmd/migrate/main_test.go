package main

import (
	"context"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4/source"
	"go-zero-admin/pkg/dbschema"
)

// 仅测试使用裁剪的旧版本目录及模拟的下一版本脚本，正式入口始终从发布清单装载可执行 SQL。
func runTo(ctx context.Context, opts options, target uint) error {
	return runFramework(ctx, opts, target, func(dir string, _ bool) (source.Driver, error) {
		return source.Open(fileURL(dir))
	})
}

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

func TestMigrationActionDefaultsToReadOnly(t *testing.T) {
	for _, args := range [][]string{nil, {"-f", "up"}, {"--dir", "up"}} {
		opts, err := parseOptions(args)
		if err != nil || opts.action != "status" {
			t.Fatalf("默认动作必须只读: %v %v", args, err)
		}
	}
	if _, err := parseOptions([]string{"up", "-action", "status"}); err == nil {
		t.Fatal("冲突的动作不应执行")
	}
	if _, err := openPreflightDB("reader@tcp(localhost:3306)/fixture?x-migrations-table=other"); err == nil {
		t.Fatal("不允许预检和迁移使用不同版本表")
	}
}

func TestForceRequiresExplicitSupportedVersion(t *testing.T) {
	t.Setenv("MYSQL_DATASOURCE", "")
	for _, arg := range []string{"", "-version=-1", "-version=0", "-version=1", fmt.Sprintf("-version=%d", dbschema.RequiredVersion+1)} {
		args := []string{"force", "-yes", "-f", filepath.Join(t.TempDir(), "missing.yaml")}
		if arg != "" {
			args = append(args, arg)
		}
		opts, err := parseOptions(args)
		if err != nil {
			t.Fatal(err)
		}
		if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "-version") {
			t.Fatalf("%q 应在读取配置前拒绝无效目标: %v", arg, err)
		}
	}
}

func TestDownRequiresContinuousScripts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		steps int
		valid bool
	}{
		{"连续回退", map[string]string{"2.down": "-- baseline", "3.down": "SELECT 3;", "4.down": "SELECT 4;"}, 2, true},
		{"缺少中间版本", map[string]string{"2.down": "-- baseline", "4.down": "SELECT 4;"}, 1, false},
		{"缺少目标版本", map[string]string{"3.down": "SELECT 3;", "4.down": "SELECT 4;"}, 2, false},
		{"只有升级脚本", map[string]string{"2.down": "-- baseline", "3.up": "SELECT 3;", "4.down": "SELECT 4;"}, 2, false},
		{"空回退脚本", map[string]string{"3.down": "SELECT 3;", "4.down": "  "}, 1, false},
		{"下穿基线", map[string]string{"2.down": "-- baseline", "3.down": "SELECT 3;", "4.down": "SELECT 4;"}, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for file, body := range tc.files {
				n, direction, _ := strings.Cut(file, ".")
				if err := os.WriteFile(filepath.Join(dir, n+"_fixture."+direction+".sql"), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			src, err := source.Open(fileURL(dir))
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			target, err := downTarget(src, 4, tc.steps)
			if (err == nil) != tc.valid || tc.valid && target != 2 {
				t.Fatalf("目标=%d，错误=%v", target, err)
			}
		})
	}
}

func TestDownRejectsIncompleteSourceBeforeFirstDDL(t *testing.T) {
	db, config, _ := newMigrationTestDB(t, "gozero_migrate_missing_down")
	if _, err := db.Exec("CREATE TABLE schema_migrations(version BIGINT PRIMARY KEY,dirty BOOLEAN NOT NULL); INSERT INTO schema_migrations VALUES (4,0)"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for file, body := range map[string]string{
		"000002_baseline.down.sql": "-- baseline",
		"000003_probe.up.sql":      "SELECT 3;",
		"000004_probe.down.sql":    "CREATE TABLE unexpected_probe(id INT);",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	opts := options{configFile: config, dir: dir, action: "down", steps: 2, yes: true}
	if err := run(t.Context(), opts); err == nil {
		t.Fatal("第二步缺少回退脚本时不得执行第一步")
	}
	assertVersion(t, db, 4)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='unexpected_probe'", 0)
}

func TestUpgradeRejectsInvalidBaselineWithoutWrites(t *testing.T) {
	db, config, _ := newMigrationTestDB(t, "gozero_migrate_invalid")
	opts, err := parseOptions([]string{"-f", config, "-dir", "../../../data/db/migrations"})
	if err != nil {
		t.Fatal(err)
	}
	opts.yes, opts.version = true, 2
	for _, action := range []string{opts.action, "preflight", "up", "down", "force", "unknown"} {
		opts.action = action
		if err := run(t.Context(), opts); err == nil {
			t.Fatalf("空库不应执行 %s", action)
		}
		assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='schema_migrations'", 0)
	}
	if _, err := db.Exec("CREATE TABLE schema_migrations(version BIGINT, dirty BOOLEAN)"); err != nil {
		t.Fatal(err)
	}
	state := func() string {
		var value string
		if err := db.QueryRow("SELECT COALESCE(GROUP_CONCAT(version,':',dirty ORDER BY version),'') FROM schema_migrations").Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, rows := range []string{"", "(1,0)", "(2,1)", "(2,NULL)", "(2,0),(2,0)", fmt.Sprintf("(%d,0)", dbschema.RequiredVersion+1)} {
		if _, err := db.Exec("DELETE FROM schema_migrations"); err != nil {
			t.Fatal(err)
		}
		if rows != "" {
			if _, err := db.Exec("INSERT INTO schema_migrations VALUES " + rows); err != nil {
				t.Fatal(err)
			}
		}
		before := state()
		for _, action := range []string{"up", "down", "force"} {
			if action == "force" && rows == "(2,1)" {
				continue
			}
			opts.action = action
			if err := run(t.Context(), opts); err == nil || strings.Contains(err.Error(), "权限策略") || state() != before {
				t.Fatalf("%s 版本异常未在权限检查前拒绝: %s %v", action, rows, err)
			}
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

func TestPreflightConnectionUsesMigrationTLSSettings(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	t.Cleanup(server.Close)
	caPath := filepath.Join(t.TempDir(), "ca.pem")
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(caPath, certificate, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tls, ca string
		valid   bool
	}{
		{"fixture-ca", caPath, true}, {"fixture-ca", "", false},
		{"true", "unused.pem", true},
	} {
		params := url.Values{"tls": {tc.tls}, "x-tls-ca": {tc.ca}, "x-statement-timeout": {"1000"}}
		db, err := openPreflightDB("reader@tcp(localhost:3306)/fixture?" + params.Encode())
		if (err == nil) != tc.valid {
			t.Fatalf("预检的 TLS 模式 %q 配置是否有效=%t", tc.tls, err == nil)
		}
		if db != nil {
			_ = db.Close()
		}
	}
}

func TestPolicyPreflightBlocksUpgradeBeforeDirty(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_migrate_preflight")
	initSQL, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	opts := options{configFile: configFile, dir: "../../../data/db/migrations", steps: int(dbschema.RequiredVersion) - 7, action: "down", yes: true}
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, 7)
	// golang-migrate 接受 URL 编码的登录名及自身专用参数，预检须指向相同的数据库。
	dsn, err := loadDataSource(configFile)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := mysqlDriver.ParseDSN(dsn)
	if err != nil || encoded.User == "" {
		t.Fatal("隔离迁移连接缺少用户名")
	}
	encoded.User = fmt.Sprintf("%%%02X", encoded.User[0]) + encoded.User[1:]
	if encoded.Params == nil {
		encoded.Params = make(map[string]string)
	}
	encoded.Params["x-no-lock"] = "false"
	t.Setenv("MYSQL_DATASOURCE", encoded.FormatDSN())
	if _, err := db.Exec("INSERT INTO sys_role(id,name,code,status,deleted_at) VALUES(9100001,'fixture','user:reserved-private',2,NOW()); INSERT INTO casbin_rule(id,ptype,v0,v1,v2,v3) VALUES(9100002,'p','hidden-fixture','*','*','GET'),(9100003,'g','old-private-value','missing-role','*','')"); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"preflight", "up"} {
		opts.action = action
		err := run(t.Context(), opts)
		if err == nil {
			t.Fatalf("%s 应拒绝旧策略", action)
		}
		for _, id := range []string{"9100001", "9100002", "9100003"} {
			if !strings.Contains(err.Error(), id) {
				t.Fatalf("%s 未报告问题行 %s", action, id)
			}
		}
		if strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "hidden-fixture") {
			t.Fatal("错误包含实际字段值")
		}
		assertVersion(t, db, 7)
	}
	if _, err := db.Exec("DELETE FROM casbin_rule WHERE id IN (9100002,9100003); DELETE FROM sys_role WHERE id=9100001"); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
}

func TestInitMarksCurrentSchemaCleanOnlyAtEnd(t *testing.T) {
	raw, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for line := range strings.Lines(string(raw)) {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			lines = append(lines, line)
		}
	}
	// 只比较版本表的控制语句，忽略排版与标识符引号。
	compact := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(lines, ""), "`", "")), ""))
	_, body, found := strings.Cut(compact, "usegozero_admin;droptableifexistsschema_migrations;createtableschema_migrations(")
	if !found {
		t.Fatal("重建业务表前必须使原版本失效并创建版本表")
	}
	_, body, _ = strings.Cut(body, ";")
	dirty := fmt.Sprintf("insertintoschema_migrations(version,dirty)values(%d,1);", dbschema.RequiredVersion)
	body, found = strings.CutPrefix(body, dirty)
	if !found {
		t.Fatal("新版本表必须先写入当前版本的 dirty 标记")
	}
	clean := fmt.Sprintf("updateschema_migrationssetdirty=0whereversion=%danddirty=1;", dbschema.RequiredVersion)
	body, found = strings.CutSuffix(body, clean)
	if !found || strings.Contains(body, "schema_migrations") {
		t.Fatal("所有结构和种子写入完成后，脚本最后一条语句才能清除 dirty 标记")
	}
}

func TestDatabaseReadinessRequiresExactCleanVersion(t *testing.T) {
	db, _, _ := newMigrationTestDB(t, "gozero_schema_ready")
	var ready bool
	if err := db.QueryRow(dbschema.ReadyQuery).Scan(&ready); err == nil {
		t.Fatal("缺少版本表应报告错误")
	}
	if _, err := db.Exec("CREATE TABLE schema_migrations(version BIGINT PRIMARY KEY,dirty BOOLEAN NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		versions    []int
		dirty, want bool
	}{
		{nil, false, false}, {[]int{7}, false, false}, {[]int{8}, false, false}, {[]int{10}, false, false},
		{[]int{dbschema.RequiredVersion}, true, false}, {[]int{dbschema.RequiredVersion + 1}, false, false},
		{[]int{8, dbschema.RequiredVersion}, false, false}, {[]int{dbschema.RequiredVersion}, false, true},
	} {
		if _, err := db.Exec("DELETE FROM schema_migrations"); err != nil {
			t.Fatal(err)
		}
		for _, version := range tc.versions {
			if _, err := db.Exec("INSERT INTO schema_migrations VALUES(?,?)", version, tc.dirty); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.QueryRow(dbschema.ReadyQuery).Scan(&ready); err != nil || ready != tc.want {
			t.Fatalf("版本=%v dirty=%v 就绪=%v 错误=%v", tc.versions, tc.dirty, ready, err)
		}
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
	assertVersion(t, db, dbschema.RequiredVersion)

	futureDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(futureDir, "000002_baseline.down.sql"), []byte("-- baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(futureDir, "000003_account_security.down.sql"), []byte("-- account security baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for version := 4; version <= int(dbschema.RequiredVersion); version++ {
		name := fmt.Sprintf("%06d_baseline.down.sql", version)
		if err := os.WriteFile(filepath.Join(futureDir, name), []byte("-- current baseline\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	future := fmt.Sprintf("%06d_future", dbschema.RequiredVersion+1)
	if err := os.WriteFile(filepath.Join(futureDir, future+".up.sql"), []byte("CREATE TABLE migration_probe (id bigint PRIMARY KEY) ENGINE=InnoDB;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(futureDir, future+".down.sql"), []byte("DROP TABLE IF EXISTS migration_probe;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts.dir = futureDir
	if err := run(ctx, opts); err == nil {
		t.Fatal("正式命令须拒绝超过发布目标的迁移源")
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	if err := runTo(ctx, opts, dbschema.RequiredVersion+1); err != nil {
		t.Fatalf("未来版本迁移失败: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion+1)
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=? AND table_name='migration_probe'", dbName).Scan(&count); err != nil || count != 1 {
		t.Fatalf("未来迁移表未创建: %d %v", count, err)
	}
	opts.action = "down"
	if err := run(ctx, opts); err == nil {
		t.Fatal("未确认的 down 必须被拒绝")
	}
	opts.yes = true
	if err := runTo(ctx, opts, dbschema.RequiredVersion+1); err != nil {
		t.Fatalf("未来版本回退失败: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	if err := db.QueryRow("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=? AND table_name='migration_probe'", dbName).Scan(&count); err != nil || count != 0 {
		t.Fatalf("未来迁移表未回退: %d %v", count, err)
	}
	opts.action = "up"
	opts.yes = false
	if err := runTo(ctx, opts, dbschema.RequiredVersion+1); err != nil {
		t.Fatalf("未来版本再次升级失败: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion+1)
	opts.action = "force"
	opts.version = dbschema.RequiredVersion
	if err := run(ctx, opts); err == nil {
		t.Fatal("未确认的 force 必须被拒绝")
	}
	opts.yes = true
	if err := runTo(ctx, opts, dbschema.RequiredVersion+1); err != nil {
		t.Fatalf("force 修复版本失败: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	opts.action = "status"
	if err := run(ctx, opts); err != nil {
		t.Fatalf("读取迁移状态失败: %v", err)
	}

	if err := os.WriteFile(filepath.Join(futureDir, future+".up.sql"), []byte("THIS IS NOT VALID SQL;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts.action = "up"
	opts.yes = false
	if err := runTo(ctx, opts, dbschema.RequiredVersion+1); err == nil {
		t.Fatal("故意损坏的迁移必须失败")
	}
	assertDirtyVersion(t, db, dbschema.RequiredVersion+1)
	opts.action = "force"
	opts.version = dbschema.RequiredVersion
	opts.yes = true
	if err := runTo(ctx, opts, dbschema.RequiredVersion+1); err != nil {
		t.Fatalf("dirty 状态修复失败: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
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
	t.Cleanup(func() { _ = root.Close() })
	if _, err := root.Exec("CREATE DATABASE " + dbName + " CHARACTER SET utf8mb4 COLLATE=utf8mb4_0900_ai_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.Exec("DROP DATABASE IF EXISTS " + dbName); err != nil {
			t.Errorf("清理本轮迁移测试库失败: %v", err)
		}
	})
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
		"CREATE TABLE sys_menu (id BIGINT UNSIGNED PRIMARY KEY, parent_id BIGINT UNSIGNED, title VARCHAR(64), name VARCHAR(64), type TINYINT, path VARCHAR(255), component VARCHAR(255), perm_code VARCHAR(128), icon VARCHAR(64), sort INT, visible TINYINT, status TINYINT, deleted_at DATETIME)",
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
	if err := run(context.Background(), opts); err == nil {
		t.Fatal("正式命令须拒绝不完整的迁移源")
	}
	assertVersion(t, db, 2)
	if err := runTo(context.Background(), opts, 3); err != nil {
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
	if err := runTo(context.Background(), opts, 3); err != nil {
		t.Fatalf("000003 回退后重新升级失败: %v", err)
	}
	assertVersion(t, db, 3)
}

func TestAuditDepartmentMigrationPreservesHistory(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_audit_dept")
	initSQL, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	const column = "TABLE_NAME='sys_audit_log' AND COLUMN_NAME='dept_id' AND IS_NULLABLE='YES'"
	assertMigrationObjectCount(t, db, "COLUMNS", column, 1)
	opts := options{configFile: configFile, dir: "../../../data/db/migrations", steps: dbschema.RequiredVersion - 10, action: "down", yes: true}
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, 10)
	assertMigrationObjectCount(t, db, "COLUMNS", column, 0)
	if _, err = db.Exec("INSERT INTO sys_audit_log(user_id,module,action,created_at) VALUES(1,'legacy','edit',FROM_UNIXTIME(1700000000))"); err != nil {
		t.Fatal(err)
	}
	opts.action = "up"
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	assertMigrationObjectCount(t, db, "COLUMNS", column, 1)
	var preserved int
	if err := db.QueryRow("SELECT COUNT(*) FROM sys_audit_log WHERE user_id=1 AND module='legacy' AND action='edit' AND UNIX_TIMESTAMP(created_at)=1700000000 AND dept_id IS NULL").Scan(&preserved); err != nil || preserved != 1 {
		t.Fatalf("升级后未保留原记录、时间或未知部门: %d %v", preserved, err)
	}
}

func TestUploadCleanupConfirmationPreservesV13(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_upload_confirmation")
	initSQL, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	const dir = "../../../data/db/migrations"
	opts := options{configFile: configFile, dir: dir, action: "down", steps: dbschema.RequiredVersion - 13, yes: true}
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, 13)
	if _, err := db.Exec(`INSERT INTO sys_file_upload_intent(bucket,object_key,visibility,next_attempt_at,attempts)
		VALUES ('test-private','pending','private','2025-01-01',0),('test-private','retry','private','2025-01-02',5)`); err != nil {
		t.Fatal(err)
	}
	opts.action = "up"
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sys_file_upload_intent WHERE first_deleted_at IS NULL AND
		((object_key='pending' AND attempts=0 AND next_attempt_at='2025-01-01') OR
		(object_key='retry' AND attempts=5 AND next_attempt_at='2025-01-02'))`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("旧登记应保留待清理状态、领取次数和到期时间，实际 %d，错误 %v", count, err)
	}
}

func TestMySQLRejectsStaleMigrationPlan(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_stale_plan")
	if _, err := db.Exec("CREATE TABLE schema_migrations (version BIGINT PRIMARY KEY,dirty BOOLEAN NOT NULL); INSERT INTO schema_migrations VALUES (12,0)"); err != nil {
		t.Fatal(err)
	}
	dsn, err := loadDataSource(configFile)
	if err != nil {
		t.Fatal(err)
	}
	// 两个连接预检时均为 12。第一个连接持锁完成回退后，第二个连接的旧计划必须作废。
	plan := migrationPlan{start: 12, target: 11}
	first, err := openMigrationDriver(dsn, plan)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := openMigrationDriver(dsn, plan)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := first.Lock(); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(first.SetVersion(11, false), first.Unlock()); err != nil {
		t.Fatal(err)
	}
	if err := second.Lock(); !errors.Is(err, errMigrationStateChanged) {
		t.Fatalf("应在执行迁移脚本前拒绝过期的回退计划，实际 %v", err)
	}
	assertVersion(t, db, 11)
}

func TestNotificationRetentionIndexesPreserveV12(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_notification_retention")
	initSQL, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	check := func(expire, offline string) {
		t.Helper()
		for index, want := range map[string]string{"idx_notification_expire": expire, "idx_notification_offline": offline} {
			var got string
			if err := db.QueryRow(`SELECT COALESCE(GROUP_CONCAT(COLUMN_NAME ORDER BY SEQ_IN_INDEX),'')
FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='sys_notification' AND INDEX_NAME=?`, index).Scan(&got); err != nil || got != want {
				t.Fatalf("%s 列为 %q，预期 %q，错误 %v", index, got, want, err)
			}
		}
	}
	const expire, offline = "status,deleted_at,expire_at,id", "status,deleted_at,updated_at,id"
	check(expire, offline)
	opts := options{configFile: configFile, dir: "../../../data/db/migrations", steps: dbschema.RequiredVersion - 12, yes: true}
	for i, action := range []string{"down", "up", "down", "up"} {
		opts.action = action
		if err := run(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		if action == "down" {
			assertVersion(t, db, 12)
			check("", "")
		} else {
			assertVersion(t, db, dbschema.RequiredVersion)
			check(expire, offline)
		}
		if i == 0 {
			if _, err := db.Exec(`INSERT INTO sys_notification(title,content,audience_type,publish_at,expire_at)
VALUES ('通知迁移样本','历史正文','ALL','2020-01-01','2020-02-01');
INSERT INTO sys_notification_read(notification_id,user_id) VALUES (LAST_INSERT_ID(),1)`); err != nil {
				t.Fatal(err)
			}
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sys_notification n JOIN sys_notification_read r ON r.notification_id=n.id
WHERE n.title='通知迁移样本' AND n.content='历史正文' AND r.user_id=1 AND n.expire_at='2020-02-01'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s 后通知或已读记录丢失：%d %v", action, n, err)
		}
	}
}

func TestExportRetentionIndexPreservesV11(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_export_retention")
	initSQL, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	checkIndex := func(want string) {
		t.Helper()
		var got string
		if err := db.QueryRow(`SELECT COALESCE(GROUP_CONCAT(COLUMN_NAME ORDER BY SEQ_IN_INDEX),'')
FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE()
AND TABLE_NAME='sys_export_task' AND INDEX_NAME='idx_export_completed'`).Scan(&got); err != nil || got != want {
			t.Fatalf("导出索引列=%q，预期 %q，错误=%v", got, want, err)
		}
	}
	const columns = "completed_at,id"
	checkIndex(columns)
	opts := options{configFile: configFile, dir: "../../../data/db/migrations", steps: dbschema.RequiredVersion - 11, yes: true}
	for i, action := range []string{"down", "up", "down", "up"} {
		opts.action = action
		if err := run(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		if action == "down" {
			assertVersion(t, db, 11)
			checkIndex("")
		} else {
			assertVersion(t, db, dbschema.RequiredVersion)
			checkIndex(columns)
		}
		if i == 0 {
			if _, err := db.Exec(`INSERT INTO sys_export_task(type,status,created_by,result_content,completed_at)
VALUES ('audit','succeeded',1,'legacy csv','2022-01-01 01:02:03')`); err != nil {
				t.Fatal(err)
			}
		}
		var preserved int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sys_export_task WHERE type='audit' AND status='succeeded'
AND created_by=1 AND result_content='legacy csv' AND completed_at='2022-01-01 01:02:03'`).Scan(&preserved); err != nil || preserved != 1 {
			t.Fatalf("%s 后旧导出数据未保留: %v", action, err)
		}
	}
}

func TestRuntimeRecoveryPreservesV9(t *testing.T) {
	db, configFile, _ := newMigrationTestDB(t, "gozero_recovery")
	initSQL, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(withoutDatabaseSelection(string(initSQL))); err != nil {
		t.Fatal(err)
	}
	opts := options{configFile: configFile, dir: "../../../data/db/migrations", steps: dbschema.RequiredVersion - 9, action: "down", yes: true}
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, 9)
	assertMigrationObjectCount(t, db, "STATISTICS", "TABLE_NAME='ai_kb_ingest_job' AND INDEX_NAME='idx_job_kb_doc'", 0)
	if _, err = db.Exec(`INSERT INTO tenant_registry(slug,domain,compose_project,mysql_root_password,jwt_access_secret,app_jwt_access_secret,updated_at) VALUES ('legacy','legacy.example.test','gozero-t-legacy','','','','2022-01-01 01:02:03');
 INSERT INTO sys_export_task(type,status,created_by,result_content) VALUES ('audit','succeeded',1,'old csv');`); err != nil {
		t.Fatal(err)
	}
	opts.action = "up"
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	var instance, token, content string
	if err = db.QueryRow("SELECT instance_id FROM tenant_registry WHERE slug='legacy' AND updated_at='2022-01-01 01:02:03'").Scan(&instance); err != nil || len(instance) != 36 || instance[14] != '1' {
		t.Fatalf("旧租户实例未正确回填或更新时间改变: %v", err)
	}
	if err = db.QueryRow("SELECT claim_token,result_content FROM sys_export_task WHERE created_by=1 AND status='succeeded'").Scan(&token, &content); err != nil || token != "" || content != "old csv" {
		t.Fatalf("旧导出数据未保留: %v", err)
	}
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_file_upload_intent'", 1)
	assertMigrationObjectCount(t, db, "STATISTICS", "TABLE_NAME='ai_kb_ingest_job' AND INDEX_NAME='idx_job_kb_doc'", 1)
	if _, err = db.Exec("UPDATE tenant_registry SET instance_id='00000000-0000-4000-8000-000000000001' WHERE slug='legacy'"); err != nil {
		t.Fatal(err)
	}
	opts.action = "down"
	if err := run(t.Context(), opts); err == nil {
		t.Fatal("不得丢弃正在使用的实例标识")
	}
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_file_upload_intent'", 1)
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
	opts := options{configFile: configFile, dir: filepath.Join("..", "..", "..", "data", "db", "migrations"), action: "down", steps: dbschema.RequiredVersion - 4, yes: true}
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
	if err := runTo(context.Background(), opts, 5); err != nil {
		t.Fatalf("000005 升级失败: %v", err)
	}
	assertVersion(t, db, 5)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_notification'", 1)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_notification_read'", 1)
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_export_task'", 1)
	opts.action = "up"
	opts.yes = false
	for _, name := range []string{"000006_task_center_menu.up.sql", "000006_task_center_menu.down.sql", "000007_delete_permission_check.up.sql", "000007_delete_permission_check.down.sql"} {
		content, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "db", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(notificationDir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := runTo(context.Background(), opts, 7); err != nil {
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
	if err := runTo(context.Background(), opts, 7); err != nil {
		t.Fatalf("000006 回退后重新升级失败: %v", err)
	}
	assertVersion(t, db, 7)
	opts.action = "up"
	opts.yes = false
	if err := runTo(context.Background(), opts, 7); err != nil {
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
	if err := runTo(context.Background(), opts, 7); err != nil {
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
