package jwtx

import (
	"errors"
	"os"
	"testing"

	"github.com/zeromicro/go-zero/core/stores/redis"

	"go-zero-admin/test/benchutil"
)

// 随机命名空间中不存在会话，真实执行 Redis 校验和拒绝分支，不创建或续期会话。
func BenchmarkAdminSessionMiss(b *testing.B) {
	addr := os.Getenv("GOZERO_BENCH_REDIS")
	if addr == "" {
		b.Skip("使用 data/scripts/benchmark.ps1 -Database 准备隔离 Redis")
	}
	namespace, err := RandomToken()
	if err != nil {
		b.Fatal(err)
	}
	client := NewSessionRedis(redis.RedisConf{Host: addr})
	defer client.Close()
	if err := client.Ping(b.Context()).Err(); err != nil {
		b.Fatal("隔离 Redis 未就绪")
	}
	store := NewSessionStore(client, namespace)
	counter := new(sessionReadCounter)
	client.AddHook(counter)
	benchutil.Measure(b, func() {
		if _, err := store.Validate(b.Context(), "expired", 7, "revoked"); !errors.Is(err, ErrSessionInvalid) {
			b.Fatal("应拒绝无效会话")
		}
	})
	if counter.calls == 0 {
		b.Fatal("未实际调用 Redis")
	}
	b.ReportMetric(float64(counter.calls)/float64(b.N+1), "Redis/op")
}
