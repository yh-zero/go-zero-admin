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
	const yaml = `Audit:
  RetentionDays: 90
Export:
  RetentionDays: 7
  CleanupBatchSize: 5
Notification:
  RetentionDays: 10
  CleanupBatchSize: 25
AiRetention:
  ContentDays: 11
  CallDays: 22
  CleanupBatchSize: 33
`
	checkNotificationConfig := func(days int) {
		t.Helper()
		for _, file := range []string{"../../etc/admin.yaml", "../../../../../docker/etc/admin-rpc.yaml"} {
			var c Config
			if err := conf.Load(file, &c, conf.UseEnv()); err != nil {
				t.Fatal(err)
			}
			n := c.Notification
			if c.AiRetention.ContentDays != days || c.AiRetention.CallDays != 2*days ||
				c.AiRetention.CleanupBatchSize != 50 || c.AiRetention.CleanupIntervalSeconds != 3600 {
				t.Fatalf("%s AI 保留配置异常", file)
			}
			if n.RetentionDays != days || n.CleanupIntervalSeconds != 3600 || n.CleanupBatchSize != 100 {
				t.Fatalf("%s 通知保留配置异常：%+v", file, n)
			}
		}
	}
	// go-zero 会在进程内缓存第一次环境读取结果，用子进程验证启用后的实际加载。
	if os.Getenv("GOZERO_TEST_RETENTION_CHILD") == "1" {
		checkNotificationConfig(5)
		for _, extra := range []string{"", yaml} {
			c := load(extra)
			if c.Audit.RetentionDays != 30 || c.Export.RetentionDays != 2 || c.Notification.RetentionDays != 5 ||
				c.AiRetention.ContentDays != 5 || c.AiRetention.CallDays != 10 {
				t.Fatalf("环境变量未生效：%+v %+v %+v", c.Audit, c.Export, c.Notification)
			}
		}
		return
	}
	t.Setenv("GOZERO_AUDIT_RETENTION_DAYS", "")
	t.Setenv("GOZERO_EXPORT_RETENTION_DAYS", "")
	t.Setenv("GOZERO_NOTIFICATION_RETENTION_DAYS", "")
	t.Setenv("GOZERO_AI_CONTENT_RETENTION_DAYS", "")
	t.Setenv("GOZERO_AI_CALL_RETENTION_DAYS", "")
	checkNotificationConfig(0)
	c := load("")
	if ai := c.AiRetention; ai.ContentDays != 0 || ai.CallDays != 0 || ai.CleanupBatchSize != 50 || ai.CleanupIntervalSeconds != 3600 {
		t.Fatal("缺少 AI 配置的已有租户应默认关闭清理")
	}
	if c.Audit.RetentionDays != 0 || c.Export.RetentionDays != 0 || c.Audit.CleanupBatchSize != 1000 || c.Export.CleanupBatchSize != 10 || c.Audit.CleanupIntervalSeconds != 3600 || c.Export.CleanupIntervalSeconds != 3600 {
		t.Fatalf("保留默认值异常：%+v %+v", c.Audit, c.Export)
	}
	if c.Notification.RetentionDays != 0 || c.Notification.CleanupIntervalSeconds != 3600 || c.Notification.CleanupBatchSize != 100 {
		t.Fatalf("通知保留默认值异常：%+v", c.Notification)
	}
	c = load(yaml)
	if ai := c.AiRetention; ai.ContentDays != 11 || ai.CallDays != 22 || ai.CleanupBatchSize != 33 {
		t.Fatal("YAML 的 AI 保留设置未生效")
	}
	if c.Audit.RetentionDays != 90 || c.Export.RetentionDays != 7 || c.Export.CleanupBatchSize != 5 || c.Notification.RetentionDays != 10 || c.Notification.CleanupBatchSize != 25 {
		t.Fatal("YAML 保留设置未生效")
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRetentionConfig$")
	cmd.Env = append(os.Environ(), "GOZERO_TEST_RETENTION_CHILD=1", "GOZERO_AUDIT_RETENTION_DAYS=30", "GOZERO_EXPORT_RETENTION_DAYS=2", "GOZERO_NOTIFICATION_RETENTION_DAYS=5",
		"GOZERO_AI_CONTENT_RETENTION_DAYS=5", "GOZERO_AI_CALL_RETENTION_DAYS=10")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
