package model

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/cache"
	zredis "github.com/zeromicro/go-zero/core/stores/redis"
)

func TestUpdateLastLoginInvalidatesBothCacheNamespaces(t *testing.T) {
	host := os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if host == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_REDIS")
	}
	db, conn := permissionTestDB(t)
	ctx := t.Context()
	name := fmt.Sprintf("cache_%d", time.Now().UnixNano())
	result, err := db.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,dept_id,status) VALUES (?,'x',1,1)", name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.ExecContext(ctx, "DELETE FROM sys_user WHERE username=?", name); err != nil {
			t.Error(err)
		}
	}()
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(&redis.Options{Addr: host})
	defer client.Close()
	keys := []string{
		fmt.Sprintf("cache:gozeroAdmin:sysUser:id:%d", id), "cache:gozeroAdmin:sysUser:username:" + name,
		fmt.Sprintf("cache:gozeroAdminNew:sysUser:id:%d", id), "cache:gozeroAdminNew:sysUser:username:" + name,
	}
	defer client.Del(ctx, keys...)
	for _, key := range keys[1:] {
		if err := client.Set(ctx, key, "old", time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
	}
	users := NewSysUserModel(conn, cache.CacheConf{{RedisConf: zredis.RedisConf{Host: host, Type: "node"}, Weight: 1}})
	if user, err := users.FindOne(ctx, uint64(id)); err != nil || user.Username != name {
		t.Fatalf("新版本不应回读旧缓存，错误 %v", err)
	}
	if n, err := client.Exists(ctx, keys...).Result(); err != nil || n != 4 {
		t.Fatalf("预热后缓存键数 %d，错误 %v", n, err)
	}
	if err := users.UpdateLastLogin(ctx, uint64(id), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if n, err := client.Exists(ctx, keys...).Result(); err != nil || n != 0 {
		t.Fatalf("更新后仍有 %d 个用户缓存，错误 %v", n, err)
	}
}
