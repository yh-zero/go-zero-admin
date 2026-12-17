package config

import (
	"os"
	"os/exec"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestPoolConfig(t *testing.T) {
	// proc.Env 缓存首次读取结果，每种部署配置使用独立进程。
	mode := os.Getenv("GOZERO_TEST_RPC_POOLS")
	if mode == "" {
		for _, tc := range []struct{ mode, open, idle, redisIdle string }{
			{"default", "", "", ""},
			{"enabled", "16", "4", "16"},
			{"invalidMysql", "16", "invalid", ""},
			{"invalidRedis", "", "", "-1"},
		} {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPoolConfig$")
			cmd.Env = append(os.Environ(), "GOZERO_TEST_RPC_POOLS="+tc.mode,
				"GOZERO_SESSION_REDIS_MAX_IDLE_CONNS="+tc.redisIdle,
				"GOZERO_MYSQL_MAX_OPEN_CONNS="+tc.open, "GOZERO_MYSQL_MAX_IDLE_CONNS="+tc.idle)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s 配置检查失败：%v %s", tc.mode, err, out)
			}
		}
		return
	}

	wantOpen, wantIdle, wantRedisIdle := 0, 0, 0
	if mode == "enabled" {
		wantOpen, wantIdle, wantRedisIdle = 16, 4, 16
	}
	for _, path := range []string{"../../etc/admin.yaml", "../../../../../docker/etc/admin-rpc.yaml"} {
		var c Config
		err := conf.Load(path, &c, conf.UseEnv())
		if mode == "invalidMysql" || mode == "invalidRedis" {
			if err == nil {
				t.Fatalf("%s 接受了无效连接数", path)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if c.Mysql.MaxOpenConns != wantOpen || c.Mysql.MaxIdleConns != wantIdle {
			t.Fatalf("%s 连接池配置为 %d/%d，预期 %d/%d", path, c.Mysql.MaxOpenConns, c.Mysql.MaxIdleConns, wantOpen, wantIdle)
		}
		if c.SessionRedisMaxIdleConns != wantRedisIdle {
			t.Fatalf("%s 会话空闲连接上限为 %d，预期 %d", path, c.SessionRedisMaxIdleConns, wantRedisIdle)
		}
	}
}
