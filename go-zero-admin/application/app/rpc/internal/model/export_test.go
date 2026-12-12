package model

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 仅测试时注入故障缓存，保留真实模型、事务与 SQL 路径。
func NewTestAppUserModel(conn sqlx.SqlConn, c cache.Cache) AppUserModel {
	return &customAppUserModel{&defaultAppUserModel{CachedConn: sqlc.NewConnWithCache(conn, c), table: "`app_user`"}}
}
