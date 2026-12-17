package model

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AiAppRoleModel = (*customAiAppRoleModel)(nil)

type (
	// AiAppRoleModel is an interface to be customized, add more methods here,
	// and implement the added methods in customAiAppRoleModel.
	AiAppRoleModel interface {
		aiAppRoleModel
	}

	customAiAppRoleModel struct {
		*defaultAiAppRoleModel
	}
)

// NewAiAppRoleModel returns a model for the database table.
func NewAiAppRoleModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) AiAppRoleModel {
	return &customAiAppRoleModel{
		defaultAiAppRoleModel: newAiAppRoleModel(conn, c, opts...),
	}
}
