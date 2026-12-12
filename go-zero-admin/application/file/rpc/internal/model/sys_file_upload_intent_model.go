package model

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SysFileUploadIntentModel = (*customSysFileUploadIntentModel)(nil)

type (
	// SysFileUploadIntentModel is an interface to be customized, add more methods here,
	// and implement the added methods in customSysFileUploadIntentModel.
	SysFileUploadIntentModel interface {
		sysFileUploadIntentModel
	}

	customSysFileUploadIntentModel struct {
		*defaultSysFileUploadIntentModel
	}
)

// NewSysFileUploadIntentModel returns a model for the database table.
func NewSysFileUploadIntentModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) SysFileUploadIntentModel {
	return &customSysFileUploadIntentModel{
		defaultSysFileUploadIntentModel: newSysFileUploadIntentModel(conn, c, opts...),
	}
}
