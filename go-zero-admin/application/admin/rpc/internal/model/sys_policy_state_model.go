package model

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SysPolicyStateModel = (*customSysPolicyStateModel)(nil)

type SysPolicyStateModel interface {
	CurrentRevision(ctx context.Context) (int64, error)
}

type customSysPolicyStateModel struct {
	conn sqlx.SqlConn
}

func NewSysPolicyStateModel(conn sqlx.SqlConn, _ cache.CacheConf, _ ...cache.Option) SysPolicyStateModel {
	return &customSysPolicyStateModel{conn: conn}
}

func (m *customSysPolicyStateModel) CurrentRevision(ctx context.Context) (int64, error) {
	var revision int64
	err := m.conn.QueryRowCtx(ctx, &revision, "SELECT revision FROM sys_policy_state WHERE id=1")
	return revision, err
}

// 先独占版本行，再读取业务状态。同一事务回滚时版本也回滚，排队的写者从最新数据重建策略。
func withPolicyRevision(change func(context.Context, sqlx.Session) error) func(context.Context, sqlx.Session) error {
	return func(ctx context.Context, session sqlx.Session) error {
		if err := bumpPolicyRevision(ctx, session); err != nil {
			return err
		}
		return change(ctx, session)
	}
}
func bumpPolicyRevision(ctx context.Context, session sqlx.Session) error {
	result, err := session.ExecCtx(ctx, "UPDATE sys_policy_state SET revision=revision+1 WHERE id=1")
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("权限策略版本行缺失")
	}
	return nil
}
