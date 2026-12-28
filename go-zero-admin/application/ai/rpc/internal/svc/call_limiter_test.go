package svc

import (
	"context"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/pkg/xerr"
)

func TestLimitsDisabled(t *testing.T) {
	if newCallLimiter(config.Limits{}, "") != nil {
		t.Fatal("默认不得连接 Redis")
	}
}

func TestSharedLimits(t *testing.T) {
	host := os.Getenv("GOZERO_AI_TEST_REDIS")
	if host == "" {
		t.Skip("仅在独立 Redis 上执行")
	}
	ip, port, err := net.SplitHostPort(host)
	if err != nil || ip != "127.0.0.1" || port == "6379" {
		t.Fatal("需要独立临时 Redis")
	}
	instance := uuid.NewString()
	c := config.Limits{RedisHost: host, UserConcurrent: 1, AppConcurrent: 1, UserDaily: 1}
	a, b := newCallLimiter(c, instance), newCallLimiter(c, instance)
	take := func(l *CallLimiter, u, app int64) func(bool) {
		t.Helper()
		done, err := l.Acquire(t.Context(), u, app)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	reject := func(u, app int64, reason string) {
		t.Helper()
		release, err := b.Acquire(t.Context(), u, app)
		code, msg, ok := xerr.FromGRPCError(err)
		if release != nil || !ok || code != 429 || !strings.Contains(msg, reason) {
			t.Fatalf("未正确返回 429 拒绝原因 %q", reason)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done, err := a.Acquire(ctx, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	reject(1, 2, "个人并发")
	reject(2, 1, "应用并发")
	take(newCallLimiter(c, uuid.NewString()), 1, 1)(false)
	cancel()
	done(false)
	active := take(b, 1, 1)
	done(false)
	reject(2, 1, "应用并发")
	active(true)
	reject(1, 2, "日限额")
	reject(1, 2, "北京时间零点重置")
	if count, err := b.client.GetCtx(t.Context(), b.prefix+"d:1"); err != nil || count != "1" {
		t.Fatal("拒绝请求不得重复扣减日限额")
	}
	take(b, 2, 1)(false)
	// 进程异常只会留下短时占用。模拟到期，迟到的归还不可释放新持有者。
	c.UserDaily = 0
	l := newCallLimiter(c, uuid.NewString())
	late := take(l, 3, 4)
	for _, suffix := range []string{"u:3", "a:4"} {
		if _, err := l.client.EvalCtx(t.Context(), `local member=redis.call("ZRANGE",KEYS[1],0,0)[1];return redis.call("ZADD",KEYS[1],1,member)`, []string{l.prefix + suffix}); err != nil {
			t.Fatal(err)
		}
	}
	active = take(l, 3, 4)
	late(true)
	if _, err := l.Acquire(t.Context(), 3, 4); err == nil {
		t.Fatal("迟到的释放覆盖了新请求")
	}
	active(true)

	c.UserConcurrent, c.AppConcurrent = 0, 3
	instance = uuid.NewString()
	clients := [2]*CallLimiter{newCallLimiter(c, instance), newCallLimiter(c, instance)}
	// 仅应用限额开启时，同一次 Redis 命令重试不能拒绝已占用的本次请求。
	keys := []string{clients[0].prefix + "u:1", clients[0].prefix + "a:1", clients[0].prefix + "d:1"}
	member := uuid.NewString()
	for range 2 {
		if n, err := clients[0].client.ScriptRunCtx(t.Context(), acquireSlot, keys, member, 0, 1, 0); err != nil || n != int64(1) {
			t.Fatal("同一并发占用重试失败")
		}
	}
	if _, err := clients[0].client.ScriptRunCtx(t.Context(), releaseSlot, keys, member, 0); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var count atomic.Int32
	var releases [16]func(bool)
	for i := range releases {
		wg.Go(func() {
			release, err := clients[i%2].Acquire(t.Context(), int64(i+1), 1)
			if err == nil {
				releases[i] = release
				count.Add(1)
			} else if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != 429 {
				t.Error("限额存储异常")
			}
		})
	}
	wg.Wait()
	for _, done := range releases {
		if done != nil {
			done(true)
		}
	}
	if count.Load() != 3 {
		t.Fatalf("并发竞争获得 %d 个名额", count.Load())
	}
}
