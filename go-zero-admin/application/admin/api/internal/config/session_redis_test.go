package config

import (
	"os"
	"os/exec"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestSessionRedisConfig(t *testing.T) {
	// proc.Env 缓存首次读取结果，隔离各次配置加载。
	const key = "GOZERO_SESSION_REDIS_MAX_IDLE_CONNS"
	if os.Getenv("GOZERO_TEST_API_SESSION_REDIS") == "" {
		for _, value := range []string{"", "16", "-1", "2147483648"} {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSessionRedisConfig$")
			cmd.Env = append(os.Environ(), "GOZERO_TEST_API_SESSION_REDIS=1", key+"="+value)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("会话空闲连接配置 %q 检查失败：%v %s", value, err, out)
			}
		}
		return
	}
	for _, path := range []string{"../../etc/admin.yaml", "../../../../../docker/etc/admin-api.yaml", "../../../../../docker/quickstart/admin-api.yaml"} {
		var c Config
		err := conf.Load(path, &c, conf.UseEnv())
		switch os.Getenv(key) {
		case "":
			if err != nil || c.SessionRedisMaxIdleConns != 0 {
				t.Fatalf("%s 默认会话空闲连接配置异常：%v", path, err)
			}
		case "16":
			if err != nil || c.SessionRedisMaxIdleConns != 16 {
				t.Fatalf("%s 未读取会话空闲连接上限：%v", path, err)
			}
		default:
			if err == nil {
				t.Fatalf("%s 接受了超出范围的空闲连接数", path)
			}
		}
	}
}
