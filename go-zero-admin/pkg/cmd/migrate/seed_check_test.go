package main

import (
	"database/sql"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4/source"
	"go-zero-admin/pkg/dbschema"
)

func newSeedDatabase(t *testing.T) (*sql.DB, options) {
	t.Helper()
	db, config, _ := newMigrationTestDB(t, "gozero_seed")
	initSQL, err := os.ReadFile("../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	execFixture(t, db, withoutDatabaseSelection(string(initSQL)))
	return db, options{configFile: config, dir: "../../../data/db/migrations", action: "audit", steps: 1}
}

func execFixture(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

func TestSeedPreflightBlocksV3CustomIDsBeforeFirstWrite(t *testing.T) {
	db, opts := newSeedDatabase(t)
	ctx := t.Context()
	opts.action, opts.yes, opts.steps = "down", true, dbschema.RequiredVersion-3
	if err := run(ctx, opts); err != nil {
		t.Fatal(err)
	}
	// 历史版本 3（ec0e808）的最大种子编号分别为 9001463 与 147。
	execFixture(t, db, "ALTER TABLE sys_menu AUTO_INCREMENT=9001464; ALTER TABLE sys_api AUTO_INCREMENT=148")
	dsn, err := loadDataSource(opts.configFile)
	if err != nil {
		t.Fatal(err)
	}
	src, err := source.Open(fileURL(opts.dir))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	opts.action = "up"
	plan, err := preflight(ctx, dsn, src, opts, dbschema.RequiredVersion)
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		execFixture(t, db, "INSERT INTO sys_menu(title,name,type) VALUES ('fixture','custom-private',2)")
	}
	execFixture(t, db, `INSERT INTO sys_api(group_name,method,path) VALUES ('fixture','GET','/private');
 INSERT INTO sys_role_menu(role_id,menu_id) VALUES (2,9001472);
 INSERT INTO sys_permission(menu_id,api_id) VALUES (9001472,148)`)
	check := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "sys_menu.id=9001472") || !strings.Contains(err.Error(), "sys_api.id=148") || strings.Contains(err.Error(), "private") {
			t.Fatalf("未安全报告两处冲突: %v", err)
		}
		assertVersion(t, db, 3)
	}
	d, err := openMigrationDriver(dsn, plan)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	check(d.Lock())
	for _, a := range []string{"preflight", "up"} {
		opts.action = a
		check(run(ctx, opts))
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sys_menu m JOIN sys_role_menu r ON r.menu_id=m.id
 JOIN sys_permission p ON p.menu_id=m.id JOIN sys_api a ON a.id=p.api_id
 WHERE m.id=9001472 AND m.name='custom-private' AND a.id=148 AND a.path='/private' AND r.role_id=2`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("自定义关联被修改: %d %v", count, err)
	}
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='sys_notification'", 0)
	// 不同编号占用同一自然键也必须在写入之前拒绝。
	execFixture(t, db, `DELETE FROM sys_permission WHERE menu_id=9001472; DELETE FROM sys_role_menu WHERE menu_id=9001472;
 DELETE FROM sys_menu WHERE name='custom-private'; UPDATE sys_api SET id=501,path='/v1/sys/notification/my' WHERE id=148`)
	if err := run(ctx, opts); err == nil || !strings.Contains(err.Error(), "sys_api.id=501") {
		t.Fatalf("同路径未拒绝: %v", err)
	}
	execFixture(t, db, "DELETE FROM sys_api WHERE id=501")
	if err := run(ctx, opts); err != nil {
		t.Fatal(err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
}

func TestSeedAuditAndRollbackPreserveCustomGrant(t *testing.T) {
	db, opts := newSeedDatabase(t)
	if err := run(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	execFixture(t, db, "DELETE FROM sys_permission WHERE menu_id=9001471 AND api_id=150; UPDATE sys_menu SET name='tenant_private' WHERE id=9001473")
	if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "sys_menu.id=9001473") || !strings.Contains(err.Error(), "sys_permission.api_id=150") {
		t.Fatalf("缺少已升级种子差异: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
	execFixture(t, db, "UPDATE sys_menu SET name='export_manage' WHERE id=9001473; INSERT INTO sys_role_menu(role_id,menu_id) VALUES (2,9001471)")
	opts.action, opts.yes, opts.steps = "down", true, dbschema.RequiredVersion-4
	if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "sys_role_menu.menu_id=9001471") {
		t.Fatalf("回退未保护额外授权: %v", err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
}

func TestDisabledExportPermissionStaysDisabledAcrossV6(t *testing.T) {
	db, opts := newSeedDatabase(t)
	ctx := t.Context()
	opts.action, opts.yes, opts.steps = "down", true, dbschema.RequiredVersion-6
	if err := run(ctx, opts); err != nil {
		t.Fatal(err)
	}
	opts.steps = 1
	for _, version := range []int{6, 5} {
		execFixture(t, db, "UPDATE sys_menu SET status=2 WHERE id=9001473; INSERT INTO sys_role_menu(role_id,menu_id) VALUES(2,9001473)")
		if err := run(ctx, opts); err == nil || !strings.Contains(err.Error(), "9001473") || !strings.Contains(err.Error(), "已停用") {
			t.Fatalf("跨越版本 6 未拒绝启用已停用权限: %v", err)
		}
		assertVersion(t, db, version)
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM sys_role_menu r JOIN sys_menu m ON r.menu_id=m.id WHERE m.id=9001473 AND m.status=2 AND r.role_id=2").Scan(&count); err != nil || count != 1 {
			t.Fatalf("停用状态或关联发生变化: %v %v", count, err)
		}
		execFixture(t, db, "UPDATE sys_menu SET status=1 WHERE id=9001473; DELETE FROM sys_role_menu WHERE role_id=2 AND menu_id=9001473")
		if err := run(ctx, opts); err != nil {
			t.Fatal(err)
		}
		opts.action = "up"
	}
	assertVersion(t, db, dbschema.RequiredVersion)
}

func TestPublishedChecksums(t *testing.T) {
	const dir = "../../../data/db/migrations"
	src, err := publishedSource(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := checkSource(src, 2, dbschema.RequiredVersion); err != nil {
		t.Fatal(err)
	}
	if sqlHash([]byte("a\r\n")) != sqlHash([]byte("a\n")) {
		t.Fatal("换行转换影响校验值")
	}
	tmp := t.TempDir()
	if err := os.WriteFile(tmp+"/000003_account_security.up.sql", []byte("SELECT 1;"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := publishedSource(tmp, false); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("没有拒绝内容漂移: %v", err)
	}
	if _, err := publishedSource(t.TempDir(), true); err == nil {
		t.Fatalf("未拒绝缺失脚本: %v", err)
	}
}

func TestPublishedSourceFreezesBothDirections(t *testing.T) {
	const base = "000003_account_security."
	tmp := t.TempDir()
	write := func(name string, body []byte) {
		t.Helper()
		if err := os.WriteFile(tmp+"/"+name, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"up.sql", "down.sql"} {
		body, err := os.ReadFile("../../../data/db/migrations/" + base + dir)
		if err != nil {
			t.Fatal(err)
		}
		write(base+dir, body)
	}
	src, err := publishedSource(tmp, false)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	write(base+"down.sql.bak", []byte("SELECT 1;"))
	if _, err := publishedSource(tmp, false); err == nil || !strings.Contains(err.Error(), ".bak") {
		t.Fatalf("未识别迁移驱动可解析的备份文件: %v", err)
	}
	for suffix, read := range map[string]func(uint) (io.ReadCloser, string, error){"up.sql": src.ReadUp, "down.sql": src.ReadDown} {
		write(base+suffix, []byte("SELECT 2;"))
		r, _, err := read(3)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		if sqlHash(got) != publishedSQL[base+suffix] {
			t.Fatalf("预检后 %s 的内容发生变化", suffix)
		}
	}
}
