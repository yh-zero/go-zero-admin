package tenantservicelogic

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func TestResetAdminSessionsOnlyClearsTargetAccount(t *testing.T) {
	host := os.Getenv("GOZERO_TENANT_TEST_REDIS")
	if host == "" {
		t.Skip("需要隔离的 GOZERO_TENANT_TEST_REDIS")
	}
	ctx := t.Context()
	// 生产脚本固定管理员 ID 为 1，单独使用隔离 Redis 的空闲逻辑库。
	client := redis.NewClient(&redis.Options{Addr: host, DB: 15})
	defer client.Close()
	name, sid := uuid.NewString(), uuid.NewString()
	keys := []string{
		"auth:{admin}:user:1", "auth:{admin}:session:" + sid, "admin:login:acct:" + name,
		"cache:gozeroAdmin:sysUser:id:1", "cache:gozeroAdmin:sysUser:username:" + name,
		"cache:gozeroAdminNew:sysUser:id:1", "cache:gozeroAdminNew:sysUser:username:" + name,
	}
	other := "cache:gozeroAdmin:sysUser:username:" + uuid.NewString()
	created := append(keys, other)
	if n, err := client.Exists(ctx, created...).Result(); err != nil || n != 0 {
		t.Fatalf("需要独立的空闲测试键，已存在 %d 个，错误 %v", n, err)
	}
	defer client.Del(ctx, created...)
	if err := client.ZAdd(ctx, keys[0], redis.Z{Score: 1, Member: sid}).Err(); err != nil {
		t.Fatal(err)
	}
	for _, key := range created[1:] {
		if err := client.Set(ctx, key, "fixture", time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := client.Eval(ctx, resetAdminSessions, nil, name).Int(); err != nil || n != 1 {
		t.Fatalf("重置结果 %d，错误 %v", n, err)
	}
	if n, err := client.Exists(ctx, keys...).Result(); err != nil || n != 0 {
		t.Fatalf("仍有 %d 个管理员会话或缓存，错误 %v", n, err)
	}
	if n, err := client.Exists(ctx, other).Result(); err != nil || n != 1 {
		t.Fatalf("不应删除其他账号的缓存，错误 %v", err)
	}
}
