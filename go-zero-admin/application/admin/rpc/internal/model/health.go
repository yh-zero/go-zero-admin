package model

import (
	"context"
	"errors"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/dbschema"
)

func CheckDatabaseHealth(ctx context.Context, conn sqlx.SqlConn) error {
	var ready bool
	if err := conn.QueryRowCtx(ctx, &ready, dbschema.ReadyQuery); err != nil {
		return err
	}
	if !ready {
		return errors.New("数据库版本未就绪")
	}
	return nil
}

// 在领取或清理的同一条 SQL 中复核版本，避免启动检查后遇到迁移仍继续写入。
var schemaGuard = " AND (" + dbschema.ReadyQuery + ")"
