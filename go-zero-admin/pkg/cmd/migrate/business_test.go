package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-zero-admin/pkg/dbschema"
)

func TestBusinessMigrationsSeparateAndCheckHistory(t *testing.T) {
	db, opts := newSeedDatabase(t)
	opts.business = true
	opts.dir = t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(opts.dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(action, want string) {
		t.Helper()
		opts.action = action
		err := run(t.Context(), opts)
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Fatalf("%s 期望 %q，得到 %v", action, want, err)
		}
	}
	const first = "000001_business.up.sql"
	const body = "CREATE TABLE biz_probe(id INT PRIMARY KEY); INSERT INTO biz_probe VALUES(1);"
	write(first, body)
	check("status", "")
	check("preflight", "")
	check("down", "只支持")
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='business_schema_migrations'", 0)
	execFixture(t, db, "UPDATE schema_migrations SET dirty=1")
	check("up", "请先升级框架")
	execFixture(t, db, "UPDATE schema_migrations SET dirty=0")
	check("up", "")
	check("up", "")
	assertVersion(t, db, dbschema.RequiredVersion)
	write(first, "DELETE FROM biz_probe;")
	check("up", "SHA256")
	write(first, body)
	write("000002_business.up.sql", "THIS IS NOT SQL")
	check("up", "dirty=true")
	check("up", "dirty=true")
	var id int
	if err := db.QueryRow("SELECT id FROM biz_probe").Scan(&id); err != nil || id != 1 {
		t.Fatalf("原业务行异常: %d %v", id, err)
	}
	assertVersion(t, db, dbschema.RequiredVersion)
}

func TestBusinessDirectoryValidation(t *testing.T) {
	opts, err := parseOptions([]string{"-business"})
	if err != nil || opts.dir != "data/db/business" || opts.action != "status" {
		t.Fatalf("业务参数错误 %v %v", opts, err)
	}
	if _, err := parseOptions([]string{"-business", "up", "-dir="}); err == nil {
		t.Fatal("显式空目录不得回落到默认业务目录")
	}
	for _, file := range []string{"000001_foo.down.sql", "000002_foo.up.sql", "000001_empty.up.sql"} {
		dir := t.TempDir()
		body := "SELECT 1;"
		if strings.Contains(file, "empty") {
			body = "  "
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := businessScripts(dir); err == nil {
			t.Fatalf("应拒绝 %s", file)
		}
	}
}

func TestBusinessMigrationRequiresCommittedTransaction(t *testing.T) {
	db, opts := newSeedDatabase(t)
	opts.business, opts.dir, opts.action = true, t.TempDir(), "up"
	execFixture(t, db, "CREATE TABLE biz_tx_probe(id INT PRIMARY KEY)")
	for file, body := range map[string]string{
		"000001_tx.up.sql":         "START TRANSACTION; INSERT INTO biz_tx_probe VALUES (1); COMMIT;",
		"000002_incomplete.up.sql": "START TRANSACTION; INSERT INTO biz_tx_probe VALUES (2);",
		"000003_unexpected.up.sql": "CREATE TABLE unexpected_ddl(id INT PRIMARY KEY);",
	} {
		if err := os.WriteFile(filepath.Join(opts.dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "未确认提交") {
		t.Fatalf("缺少 COMMIT 未中止: %v", err)
	}
	var value int
	if err := db.QueryRow("SELECT SUM(id) FROM biz_tx_probe").Scan(&value); err != nil || value != 1 {
		t.Fatalf("业务数据提交异常: %v %v", value, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM business_schema_migrations WHERE version=2 AND dirty=1").Scan(&value); err != nil || value != 1 {
		t.Fatalf("未保留 dirty: %v %v", value, err)
	}
	assertMigrationObjectCount(t, db, "TABLES", "TABLE_NAME='unexpected_ddl'", 0)
	assertVersion(t, db, dbschema.RequiredVersion)
}
