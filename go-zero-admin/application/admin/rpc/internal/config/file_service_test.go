package config

import (
	"os"
	"os/exec"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestOmittedFileRpc(t *testing.T) {
	var c Config
	if err := conf.LoadFromYamlBytes([]byte(`Name: admin-rpc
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
`), &c); err != nil {
		t.Fatal(err)
	}
	if c.FileRpc != nil {
		t.Fatal("省略文件配置时不应构造客户端配置")
	}
}

func TestFileServiceConfig(t *testing.T) {
	const key = "GOZERO_DISABLE_FILE_SERVICE"
	// go-zero 的 proc.Env 按进程缓存，分别启动新进程模拟有无环境变量。
	if os.Getenv("TEST_FILE_CONFIG_CHILD") == "" {
		t.Setenv("TEST_FILE_CONFIG_CHILD", "1")
		t.Setenv(key, "true")
		for _, disabled := range []bool{true, false} {
			if !disabled {
				if err := os.Unsetenv(key); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestFileServiceConfig$")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("检查文件服务配置失败：%v %s", err, out)
			}
		}
		return
	}
	disabled := os.Getenv(key) == "true"
	for _, path := range []string{"../../etc/admin.yaml", "../../../../../docker/etc/admin-rpc.yaml"} {
		var c Config
		if err := conf.Load(path, &c, conf.UseEnv()); err != nil {
			t.Fatal(err)
		}
		if c.FileRpc == nil || c.DisableFileService != disabled {
			t.Fatalf("%s 文件服务配置不符，预期禁用=%v", path, disabled)
		}
	}
}
