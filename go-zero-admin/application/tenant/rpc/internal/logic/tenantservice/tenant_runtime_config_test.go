package tenantservicelogic

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/conf"
	"go-zero-admin/application/tenant/rpc/internal/config"
	"go-zero-admin/application/tenant/rpc/internal/model"
	"go-zero-admin/application/tenant/rpc/internal/svc"
	"go-zero-admin/pkg/objectstorage"
)

func TestTenantAISnapshots(t *testing.T) {
	t.Setenv("AI_CONNECTION_KEY", "platform-only")
	t.Setenv("AI_ALLOWED_BASES", "https://platform.example.test/v1")
	t.Setenv("AI_INSTANCE_ID", "platform-instance")
	t.Setenv("AI_DIFY_KEY", "platform-only")
	s := new(svc.ServiceContext)
	s.Config.Tenant.StateDir = t.TempDir()
	create := func(slug string) *model.TenantRegistry {
		t.Helper()
		tenant := &model.TenantRegistry{Slug: slug, InstanceId: uuid.NewString()}
		if err := renderTenantEnv(s, tenant, objectstorage.Config{}); err != nil {
			t.Fatal(err)
		}
		return tenant
	}
	read := func(tenant *model.TenantRegistry) ([]byte, string) {
		t.Helper()
		path := tenantEnvPath(s, tenant)
		data, err := os.ReadFile(path)
		if err != nil || !matchesTenantEnv(data, tenant) {
			t.Fatal("租户快照不可用")
		}
		var ai struct {
			InstanceId, AllowedBases, ConnectionKey string
			Limits                                  *struct {
				RedisHost, RedisPass                     string
				UserConcurrent, AppConcurrent, UserDaily int
			}
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			name, value, _ := strings.Cut(line, "=")
			if !strings.HasSuffix(name, "_CONFIG_B64") {
				continue
			}
			raw, err := base64.StdEncoding.DecodeString(value)
			if err != nil || bytes.Contains(raw, []byte("platform")) {
				t.Fatal("租户配置无效或继承了平台设置")
			}
			if name == "AI_CONFIG_B64" {
				if json.Unmarshal(raw, &ai) != nil || ai.InstanceId != tenant.InstanceId || bytes.Contains(raw, []byte("Connections")) {
					t.Fatal("AI 实例标识或连接隔离异常")
				}
			} else if bytes.Contains(raw, []byte("ConnectionKey")) {
				t.Fatal("AI 主密钥出现在其他服务")
			}
		}
		if ai.InstanceId == "" {
			t.Fatal("缺少 AI 快照")
		}
		if tenant.Slug == "old" {
			if ai.ConnectionKey != "" || ai.AllowedBases != "" || ai.Limits != nil {
				t.Fatal("未配置时不应启用动态连接或额度")
			}
		} else {
			key, err := base64.StdEncoding.DecodeString(ai.ConnectionKey)
			if err != nil || len(key) != 32 || ai.AllowedBases != "https://tenant.example.test/v1,http://rag.example.test/api/v1" {
				t.Fatal("AI 主密钥或白名单不正确")
			}
			l := ai.Limits
			if l == nil || l.RedisHost != "redis:6379" || l.RedisPass != "" || l.UserConcurrent != 2 || l.AppConcurrent != 5 || l.UserDaily != 50 {
				t.Fatal("AI 额度未使用租户 Redis")
			}
		}
		return data, ai.ConnectionKey
	}
	old := create("old")
	before, _ := read(old)
	s.Config.Tenant.AiAllowedBases = "https://tenant.example.test/v1/, http://rag.example.test/api/v1,https://tenant.example.test/v1"
	s.Config.Tenant.AiUserConcurrent = 2
	s.Config.Tenant.AiAppConcurrent = 5
	s.Config.Tenant.AiUserDaily = 50
	first := create("first")
	_, a := read(first)
	_, b := read(create("second"))
	if a == b {
		t.Fatal("两个租户共用了主密钥")
	}
	for _, tenant := range []*model.TenantRegistry{old, first} {
		if err := renderTenantEnv(s, tenant, objectstorage.Config{}); !os.IsExist(err) {
			t.Fatal("快照不应被覆盖")
		}
		if err := checkTenantEnv(s, tenant); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := read(old)
	_, again := read(first)
	if !bytes.Equal(before, after) || a != again {
		t.Fatal("已有租户快照或主密钥被改写")
	}
}

func TestTenantAIPolicy(t *testing.T) {
	for _, v := range []string{"https://user@ai.example.test/v1", "https://ai.example.test/?key=hidden", "file:///tmp", "https://ai.example.test/$HOME", "http://ai.example.test/../a"} {
		if _, err := tenantAIBases(v); err == nil || strings.Contains(err.Error(), v) {
			t.Fatal("无效白名单未被安全拒绝")
		}
	}
	c := config.Config{}
	c.Tenant.AiUserDaily = 1
	ai := map[string]any{}
	if err := configureTenantAI(ai, c, "", map[string]any{"Host": "redis:6379", "Pass": "tenant-only"}); err != nil {
		t.Fatal(err)
	}
	if ai["Limits"].(map[string]any)["RedisPass"] != "tenant-only" {
		t.Fatal("租户 Redis 凭据未同步")
	}
}

func TestTenantAIEnvironment(t *testing.T) {
	if os.Getenv("GOZERO_TENANT_AI_TEST_CHILD") == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTenantAIEnvironment$")
		cmd.Env = append(os.Environ(), "GOZERO_TENANT_AI_TEST_CHILD=1", "GOZERO_EDGE_PROXY_IP=172.29.0.9",
			"GOZERO_TENANT_AI_ALLOWED_BASES=https://ai.example.test/v1", "GOZERO_TENANT_AI_USER_CONCURRENT=3",
			"GOZERO_TENANT_AI_APP_CONCURRENT=7", "GOZERO_TENANT_AI_USER_DAILY=100")
		if err := cmd.Run(); err != nil {
			t.Fatal("新租户 AI 环境配置未生效", err)
		}
		return
	}
	for _, path := range []string{"../../../etc/tenant.yaml", "../../../../../../docker/etc/tenant-rpc.yaml"} {
		var c config.Config
		if err := conf.Load(path, &c, conf.UseEnv()); err != nil {
			t.Fatal(err)
		}
		if c.Tenant.AiAllowedBases != "https://ai.example.test/v1" || c.Tenant.AiUserConcurrent != 3 || c.Tenant.AiAppConcurrent != 7 || c.Tenant.AiUserDaily != 100 {
			t.Fatal("AI 环境变量未加载")
		}
	}
}

func TestTenantRuntimeConfigKeepsProxyAndUploadBudgets(t *testing.T) {
	for _, mode := range []string{"host", "compose"} {
		t.Run(mode, func(t *testing.T) {
			root := filepath.Join("..", "..", "..", "..", "..", "..")
			path := filepath.Join(root, "application/tenant/rpc/etc/tenant.yaml")
			if mode == "compose" {
				t.Setenv("GOZERO_EDGE_PROXY_IP", "172.29.0.9")
				path = filepath.Join(root, "docker/etc/tenant-rpc.yaml")
			}
			var c config.Config
			if err := conf.Load(path, &c, conf.UseEnv()); err != nil {
				t.Fatal(err)
			}
			c.Tenant.StateDir = t.TempDir()
			tenant := &model.TenantRegistry{Slug: "config-test", ComposeProject: "gozero-t-config-test", InstanceId: uuid.NewString()}
			s := &svc.ServiceContext{Config: c}
			if err := renderTenantEnv(s, tenant, objectstorage.Config{RequestTimeoutSeconds: 30}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(tenantEnvPath(s, tenant))
			if err != nil {
				t.Fatal(err)
			}
			configs := map[string][]byte{}
			for _, line := range strings.Split(string(data), "\n") {
				key, value, ok := strings.Cut(line, "=")
				if !ok || !strings.HasSuffix(key, "_CONFIG_B64") {
					continue
				}
				decoded, err := base64.StdEncoding.DecodeString(value)
				if err != nil {
					t.Fatal(err)
				}
				configs[key] = decoded
			}
			var api struct {
				TrustedProxies []string
				FileRpc        struct{ Timeout int64 }
			}
			var file struct {
				Timeout int64
				Storage struct{ RequestTimeoutSeconds int64 }
			}
			if err := json.Unmarshal(configs["API_CONFIG_B64"], &api); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(configs["FILE_CONFIG_B64"], &file); err != nil {
				t.Fatal(err)
			}
			wantProxy := []string{"172.21.0.2/32"}
			if mode == "compose" {
				wantProxy = []string{"172.29.0.9/32"}
			}
			if !reflect.DeepEqual(api.TrustedProxies, wantProxy) {
				t.Errorf("租户只能信任已配置edge代理，实际=%v，期望=%v", api.TrustedProxies, wantProxy)
			}
			if file.Timeout <= file.Storage.RequestTimeoutSeconds*1000 || api.FileRpc.Timeout <= file.Timeout {
				t.Errorf("租户上传预算不完整：storage=%ds、server=%dms、client=%dms", file.Storage.RequestTimeoutSeconds, file.Timeout, api.FileRpc.Timeout)
			}
		})
	}
}
