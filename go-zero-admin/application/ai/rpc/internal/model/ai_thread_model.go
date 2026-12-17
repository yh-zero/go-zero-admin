package model

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AiThreadModel = (*customAiThreadModel)(nil)

type (
	// AiThreadModel is an interface to be customized, add more methods here,
	// and implement the added methods in customAiThreadModel.
	AiThreadModel interface {
		aiThreadModel
	}

	customAiThreadModel struct {
		*defaultAiThreadModel
	}
)

// NewAiThreadModel returns a model for the database table.
func NewAiThreadModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) AiThreadModel {
	return &customAiThreadModel{
		defaultAiThreadModel: newAiThreadModel(conn, c, opts...),
	}
}
