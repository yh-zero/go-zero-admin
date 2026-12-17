package model

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AiAppModel = (*customAiAppModel)(nil)

type (
	// AiAppModel is an interface to be customized, add more methods here,
	// and implement the added methods in customAiAppModel.
	AiAppModel interface {
		aiAppModel
	}

	customAiAppModel struct {
		*defaultAiAppModel
	}
)

// NewAiAppModel returns a model for the database table.
func NewAiAppModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) AiAppModel {
	return &customAiAppModel{
		defaultAiAppModel: newAiAppModel(conn, c, opts...),
	}
}
