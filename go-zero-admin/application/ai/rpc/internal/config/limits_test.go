package config

import (
	"os"
	"os/exec"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestLimits(t *testing.T) {
	// go-zero 缓存首次读取的环境变量，独立进程分别核对两种部署与旧快照。
	mode := os.Getenv("GOZERO_TEST_AI_LIMITS")
	if mode == "" {
		for _, tc := range []struct{ mode, user, app, daily string }{
			{"default", "", "", ""}, {"enabled", "2", "10", "8"}, {"invalid", "1", "-1", "0"}, {"over", "0", "0", "100000001"},
		} {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestLimits$")
			cmd.Env = append(os.Environ(), "GOZERO_TEST_AI_LIMITS="+tc.mode, "GOZERO_AI_USER_CONCURRENT="+tc.user,
				"GOZERO_AI_APP_CONCURRENT="+tc.app, "GOZERO_AI_USER_DAILY="+tc.daily, "GOZERO_AI_REDIS_HOST=", "GOZERO_AI_REDIS_PASS=")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("配置 %s 校验失败 %s", tc.mode, out)
			}
		}
		return
	}
	for path, host := range map[string]string{"../../etc/ai.yaml": "127.0.0.1:6379", "../../../../../docker/etc/ai-rpc.yaml": "redis:6379"} {
		var c Config
		err := conf.Load(path, &c, conf.UseEnv())
		if mode == "invalid" || mode == "over" {
			if err == nil {
				t.Fatal("应拒绝越界配置")
			}
			continue
		}
		want := Limits{RedisHost: host}
		if mode == "enabled" {
			want.UserConcurrent, want.AppConcurrent, want.UserDaily = 2, 10, 8
		}
		if err != nil || c.Limits != want {
			t.Fatalf("%s 限额加载异常", path)
		}
	}
	if mode == "default" {
		var c Config
		if err := conf.LoadFromYamlBytes([]byte("Name: ai-rpc\nListenOn: 127.0.0.1:6004\nMysql:\n  DataSource: test\n"), &c); err != nil {
			t.Fatal(err)
		}
	}
}
