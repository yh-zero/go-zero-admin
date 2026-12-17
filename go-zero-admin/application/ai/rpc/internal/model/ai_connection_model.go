package model

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AiConnectionModel = (*customAiConnectionModel)(nil)

type (
	// AiConnectionModel is an interface to be customized, add more methods here,
	// and implement the added methods in customAiConnectionModel.
	AiConnectionModel interface {
		aiConnectionModel
	}

	customAiConnectionModel struct {
		*defaultAiConnectionModel
	}
)

// NewAiConnectionModel returns a model for the database table.
func NewAiConnectionModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) AiConnectionModel {
	return &customAiConnectionModel{
		defaultAiConnectionModel: newAiConnectionModel(conn, c, opts...),
	}
}
