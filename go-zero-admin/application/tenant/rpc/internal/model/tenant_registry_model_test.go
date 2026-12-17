package model

import (
	"context"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestInitializeTenantDatabaseMatchesSeed(t *testing.T) {
	seed, err := os.Open("../../../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	defer seed.Close()

	tables := make(map[string]bool)
	var cleanup string
	err = InitializeTenantDatabase(t.Context(), seed, "tenant_admin", "test-hash", func(_ context.Context, input io.Reader) ([]byte, error) {
		data, err := io.ReadAll(input)
		if err != nil {
			return nil, err
		}
		if input == seed {
			create := regexp.MustCompile("(?im)^CREATE TABLE (?:IF NOT EXISTS )?`([a-z0-9_]+)`")
			for _, match := range create.FindAllSubmatch(data, -1) {
				tables[string(match[1])] = true
			}
			return nil, nil
		}
		if len(tables) == 0 || cleanup != "" {
			t.Fatal("应先导入完整种子，再清理一次租户数据")
		}
		cleanup = string(data)
		return []byte("1\n"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range regexp.MustCompile(`(?im)^DELETE FROM ([a-z0-9_]+)`).FindAllStringSubmatch(cleanup, -1) {
		if !tables[match[1]] {
			t.Errorf("租户清理引用了新库中不存在的表 %s", match[1])
		}
	}
	for _, table := range []string{"ai_call", "ai_thread", "ai_app_role", "ai_app", "ai_connection"} {
		if !strings.Contains(cleanup, "DELETE FROM "+table+";") {
			t.Errorf("新租户不应继承种子表 %s 的数据", table)
		}
	}
}
