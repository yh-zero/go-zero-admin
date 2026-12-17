package model

import (
	"context"
	"database/sql"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/core/syncx"
)

// 旧版由另一库名生成的七个模型仍可能被回退实例读取。只读写新键，提交后
// 同批删除旧键。装配在 sqlc 下方，使生成的增删改和手写事务走同一失效逻辑。
type transitionCache struct{ cache.Cache }

var (
	modelFlights = syncx.NewSingleFlight()
	modelStats   = cache.NewStat("admin-model")
)

func newTransitionConn(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) sqlc.CachedConn {
	base := cache.New(c, modelFlights, modelStats, sql.ErrNoRows, opts...)
	return sqlc.NewConnWithCache(conn, transitionCache{base})
}

func (c transitionCache) Del(keys ...string) error {
	return c.DelCtx(context.Background(), keys...)
}

func (c transitionCache) DelCtx(ctx context.Context, keys ...string) error {
	all := make([]string, 0, 2*len(keys))
	all = append(all, keys...)
	for _, key := range keys {
		if suffix, ok := strings.CutPrefix(key, "cache:gozeroAdmin:"); ok {
			all = append(all, "cache:gozeroAdminNew:"+suffix)
		}
	}
	return c.Cache.DelCtx(ctx, all...)
}
