package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWorkflowScope(t *testing.T) {
	modules := []string{"admin", "app"}
	steps, err := generationPlan([]string{"api", "rpc:admin"}, modules)
	if err != nil || !reflect.DeepEqual(steps, [][]string{{"rpc", "admin"}, {"api"}, {"swagger"}}) {
		t.Fatal(steps, err)
	}
	for _, args := range [][]string{nil, {"api", "api"}, {"rpc:"}, {"api", "rpc:bad"}, {"model"}, {"admin"}} {
		if _, err = generationPlan(args, modules); err == nil {
			t.Fatal("误接受生成范围", args)
		}
	}
	dir := t.TempDir()
	t.Setenv("GOZERO_DEV_CALLER", dir)
	if got, e := callerPath("sample"); e != nil || got != filepath.Join(dir, "sample") {
		t.Fatal(got, e)
	}
	if createExample(dir) == nil {
		t.Fatal("不能覆盖已有目录")
	}
}

func TestPermissionDraft(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("../../..", swagger))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"", "admin'", "user/list", "../", "a b"} {
		if _, err := permissionDraft(m, raw); err == nil {
			t.Fatal("不应接受", m)
		}
	}
	d, err := permissionDraft("product", raw)
	if err != nil || !strings.Contains(d, "sys:product:export") || strings.Contains(d, "sys_role_menu") {
		t.Fatal(err, d)
	}
	d, err = permissionDraft("user", raw)
	if err != nil || !strings.Contains(d, "GET /v1/sys/user/list") || strings.Contains(d, "/v1/sys/user_") {
		t.Fatal(err, d)
	}
}

func TestBackupRejectsInvalidInput(t *testing.T) {
	for _, args := range [][]string{{"backup"}, {"backup", "--target", "unknown"}, {"verify-backup", "--file", ""}, {"backup", "--target", "demo", "--force"}} {
		if backupCommand(args) == nil {
			t.Fatal("误接受参数", args)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "database.sql")
	if err := os.WriteFile(path, []byte("SELECT 1;"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyBackup(t.Context(), path, nil); err == nil || !strings.Contains(err.Error(), "manifest") {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"target":"demo","database":"gozero_admin","created":"2026-01-01T00:00:00Z","sha256":"bad"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyBackup(t.Context(), path, nil); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_HOST", "ssh://example.test")
	if err := withValidationDB(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "仅支持本机") {
		t.Fatal(err)
	}
}

// 先销毁临时源库，再从 SQL 建立不同的临时库。整个测试不连接已运行的 Compose 项目。
func TestBackupRoundTrip(t *testing.T) {
	if os.Getenv("GOZERO_DEV_DOCKER_TEST") != "1" {
		t.Skip("设置 GOZERO_DEV_DOCKER_TEST=1 以运行隔离 MySQL 测试")
	}
	ctx := t.Context()
	dir := t.TempDir()
	var path string
	err := withValidationDB(ctx, func(id string) error {
		src, err := os.Open("../../../data/db/init/mysql-all.sql")
		if err != nil {
			return err
		}
		defer src.Close()
		if err = restoreSQL(ctx, id, src); err != nil {
			return err
		}
		// 用非默认排序规则，确保没有预建的目标库覆盖备份的建库语句。
		if _, err = mysqlQuery(ctx, id, "ALTER DATABASE gozero_admin CHARACTER SET utf8mb4 COLLATE utf8mb4_bin; CREATE TABLE verification_sample (v VARBINARY(32)); INSERT INTO verification_sample VALUES (X'00FF')"); err != nil {
			return err
		}
		path, err = exportBackup(ctx, id, "demo", dir)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = verifyBackup(ctx, path, func(id string) error {
		v, err := mysqlQuery(ctx, id, "SELECT CONCAT(@@collation_database, ':', HEX(v)) FROM verification_sample")
		if err != nil || v != "utf8mb4_bin:00FF" {
			return errors.New("数据库排序规则或二进制值恢复不一致")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
