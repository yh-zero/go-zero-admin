package benchutil

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	goredis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// Storage 只允许基准脚本创建的本轮实例写入测试账号、会话和审计。所有数据随容器移除。
func Storage(b *testing.B) (*sql.DB, cache.CacheConf) {
	b.Helper()
	name, runID := os.Getenv("GOZERO_BENCH_NAME"), os.Getenv("GOZERO_BENCH_REDIS_ID")
	if name == "" && runID == "" {
		b.Skip("使用 data/scripts/benchmark.ps1 -Database 启动隔离写入基准")
	}
	addr := os.Getenv("GOZERO_BENCH_REDIS")
	dsn := os.Getenv("GOZERO_BENCH_DSN")
	if !strings.HasPrefix(name, "gozero-bench-") || len(runID) != 40 ||
		!strings.HasPrefix(addr, "127.0.0.1:") || !strings.Contains(dsn, "@tcp(127.0.0.1:") {
		b.Fatal("基准库标识或本机临时端口无效")
	}
	sqlx.DisableLog()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		b.Fatal("基准库配置无效")
	}
	b.Cleanup(func() { db.Close() })
	var host string
	if err := db.QueryRowContext(b.Context(), "SELECT @@hostname").Scan(&host); err != nil || host != name {
		b.Fatal("MySQL 并非本轮隔离实例")
	}
	client := goredis.NewClient(&goredis.Options{Addr: addr})
	defer client.Close()
	info, err := client.Info(b.Context(), "server").Result()
	if err != nil || !strings.Contains(info, "run_id:"+runID+"\r\n") {
		b.Fatal("Redis 并非本轮隔离实例")
	}
	return db, cache.CacheConf{{RedisConf: redis.RedisConf{Host: addr, Type: "node"}, Weight: 1}}
}
