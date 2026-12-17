package jwtx

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type sessionReadCounter struct{ calls int }

func (*sessionReadCounter) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (c *sessionReadCounter) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		c.calls++
		return next(ctx, cmds)
	}
}
func (c *sessionReadCounter) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		c.calls++
		return next(ctx, cmd)
	}
}

func TestSessionClientDeadlineAndClose(t *testing.T) {
	for _, secure := range []bool{false, true} {
		conf := redis.RedisConf{Host: "127.0.0.1:1", Tls: secure}
		client := NewSessionRedis(conf)
		opts := client.Options()
		if opts.Addr != conf.Host || !opts.ContextTimeoutEnabled || (opts.TLSConfig != nil) != secure ||
			(secure && opts.TLSConfig.MinVersion < tls.VersionTLS12) {
			t.Error("会话客户端未沿用地址、请求超时或 TLS 配置")
		}
		if err := NewSessionStore(client, "test").Close(); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(client.Ping(t.Context()).Err(), goredis.ErrClosed) {
			t.Error("会话退出后连接池仍然可用")
		}
	}
}

func TestSessionRedisMaxIdleConns(t *testing.T) {
	conf := redis.RedisConf{Host: "127.0.0.1:1", Tls: true}
	original := NewSessionRedis(conf)
	defer original.Close()
	base := original.Options()
	if base.MaxIdleConns != 0 {
		t.Fatal("默认会话客户端应沿用 go-redis 的空闲连接策略")
	}
	for _, idle := range []int{0, 16} {
		client := NewSessionRedisWithMaxIdleConns(conf, idle)
		defer client.Close()
		opts := client.Options()
		if opts.MaxIdleConns != idle || opts.MaxActiveConns != base.MaxActiveConns ||
			opts.PoolSize != base.PoolSize || opts.MinIdleConns != base.MinIdleConns ||
			opts.ConnMaxIdleTime != base.ConnMaxIdleTime || opts.ConnMaxLifetime != base.ConnMaxLifetime {
			t.Fatalf("会话连接池应只调整空闲连接上限为 %d", idle)
		}
	}
}

func TestListSessionsBoundedRead(t *testing.T) {
	addr := os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if addr == "" {
		t.Skip("需要隔离 Redis")
	}
	ctx := t.Context()
	client := NewSessionRedis(redis.RedisConf{Host: addr})
	defer client.Close()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatal("无法连接隔离 Redis")
	}
	counter := new(sessionReadCounter)
	client.AddHook(counter)
	namespace := fmt.Sprintf("list-test-%d", time.Now().UnixNano())
	store := NewSessionStore(client, namespace+"-admin")
	const user = 7
	index := store.userKey(user)
	keys := []string{index}
	defer func() {
		if err := client.Del(ctx, keys...).Err(); err != nil {
			t.Error("清理测试会话失败")
		}
	}()
	list := func(want int) []*Session {
		t.Helper()
		counter.calls = 0
		items, err := store.List(ctx, user)
		if err != nil || len(items) != want {
			t.Fatalf("预期 %d 台设备，实际 %d 台，读取失败 %t", want, len(items), err != nil)
		}
		if counter.calls != 1 {
			t.Errorf("%d 台设备列表发起 %d 次 Redis 调用，预期 1 次", want, counter.calls)
		}
		return items
	}
	if _, err := store.List(ctx, 0); !errors.Is(err, ErrSessionInvalid) || counter.calls != 0 {
		t.Fatal("非法用户不应读取会话")
	}
	list(0)
	other := NewSessionStore(client, namespace+"-app")
	appSession, _, err := other.Create(ctx, user, "fixture", 1, "", "", 2*time.Hour)
	if err != nil {
		t.Fatal("无法建立另一命名空间的测试会话")
	}
	defer func() {
		if err := other.RevokeAll(ctx, user); err != nil {
			t.Error("清理另一命名空间失败")
		}
	}()
	list(0)
	var created []*Session
	for i := range 20 {
		item, _, err := store.Create(ctx, user, "fixture", 1, "", "", time.Hour+time.Duration(i)*time.Minute)
		if err != nil {
			t.Fatal("无法建立测试会话")
		}
		created = append(created, item)
		keys = append(keys, store.sessionKey(item.Id))
	}
	for i, item := range list(20) {
		if item.Id != created[19-i].Id {
			t.Fatal("未按到期时间倒序返回")
		}
	}
	if items, err := other.List(ctx, user); err != nil || len(items) != 1 || items[0].Id != appSession.Id {
		t.Fatal("同一用户在不同命名空间的会话必须隔离")
	}
	if err := store.Revoke(ctx, user, created[0].Id); err != nil {
		t.Fatal("无法撤销测试会话")
	}
	// 过期索引应清除，悬空索引和损坏、过期、其他用户的会话都不能返回。
	if err := client.ZAdd(ctx, index, goredis.Z{Score: 1, Member: "expired"}).Err(); err != nil {
		t.Fatal("无法添加过期索引")
	}
	missing := store.sessionKey(created[1].Id)
	if err := client.Del(ctx, missing).Err(); err != nil {
		t.Fatal("无法构造悬空索引")
	}
	for i, raw := range []string{"{", `{"user_id":"7","expires_at":1}`, `{"user_id":"8","expires_at":4102444800}`} {
		if err := client.Set(ctx, store.sessionKey(created[2+i].Id), raw, time.Minute).Err(); err != nil {
			t.Fatal("无法构造异常会话")
		}
	}
	for i, item := range list(15) {
		if item.Id != created[19-i].Id {
			t.Fatal("返回了无效或其他用户的会话")
		}
	}
	if err := client.ZScore(ctx, index, "expired").Err(); !errors.Is(err, goredis.Nil) {
		t.Fatal("过期索引未清除")
	}
	if err := client.LPush(ctx, missing, "wrong-kind").Err(); err != nil {
		t.Fatal("无法构造 Redis 类型错误")
	}
	if items, err := store.List(ctx, user); err == nil || items != nil {
		t.Fatal("Redis 读取错误必须透传，不能返回部分会话")
	}
}
