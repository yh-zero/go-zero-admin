package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestRetentionConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.yaml")
	const base = `Name: admin-rpc
ListenOn: 127.0.0.1:6001
Mysql:
  DataSource: test
CacheRedis:
  - Host: 127.0.0.1:6379
JwtAuth:
  AccessSecret: test
  AccessExpire: 60
Captcha:
  ExpireSeconds: 60
`
	load := func(extra string) Config {
		t.Helper()
		if err := os.WriteFile(path, []byte(base+extra), 0600); err != nil {
			t.Fatal(err)
		}
		var c Config
		if err := conf.Load(path, &c, conf.UseEnv()); err != nil {
			t.Fatal(err)
		}
		return c
	}
	const yaml = "Audit:\n  RetentionDays: 90\nExport:\n  RetentionDays: 7\n  CleanupBatchSize: 5\n"
	// go-zero 会在进程内缓存第一次环境读取结果，用子进程验证启用后的实际加载。
	if os.Getenv("GOZERO_TEST_RETENTION_CHILD") == "1" {
		for _, extra := range []string{"", yaml} {
			c := load(extra)
			if c.Audit.RetentionDays != 30 || c.Export.RetentionDays != 2 {
				t.Fatalf("环境变量未生效：%+v %+v", c.Audit, c.Export)
			}
		}
		return
	}
	t.Setenv("GOZERO_AUDIT_RETENTION_DAYS", "")
	t.Setenv("GOZERO_EXPORT_RETENTION_DAYS", "")
	c := load("")
	if c.Audit.RetentionDays != 0 || c.Export.RetentionDays != 0 || c.Audit.CleanupBatchSize != 1000 || c.Export.CleanupBatchSize != 10 || c.Audit.CleanupIntervalSeconds != 3600 || c.Export.CleanupIntervalSeconds != 3600 {
		t.Fatalf("保留默认值异常：%+v %+v", c.Audit, c.Export)
	}
	c = load(yaml)
	if c.Audit.RetentionDays != 90 || c.Export.RetentionDays != 7 || c.Export.CleanupBatchSize != 5 {
		t.Fatal("YAML 保留设置未生效")
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRetentionConfig$")
	cmd.Env = append(os.Environ(), "GOZERO_TEST_RETENTION_CHILD=1", "GOZERO_AUDIT_RETENTION_DAYS=30", "GOZERO_EXPORT_RETENTION_DAYS=2")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
