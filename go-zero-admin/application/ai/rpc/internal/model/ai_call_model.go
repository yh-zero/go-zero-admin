package model

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AiCallModel = (*customAiCallModel)(nil)

type (
	// AiCallModel is an interface to be customized, add more methods here,
	// and implement the added methods in customAiCallModel.
	AiCallModel interface {
		aiCallModel
	}

	customAiCallModel struct {
		*defaultAiCallModel
	}
)

// NewAiCallModel returns a model for the database table.
func NewAiCallModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) AiCallModel {
	return &customAiCallModel{
		defaultAiCallModel: newAiCallModel(conn, c, opts...),
	}
}
