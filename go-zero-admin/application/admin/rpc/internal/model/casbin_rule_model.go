package model

import (
	"context"
	"fmt"

	"go-zero-admin/pkg/casbinauth"

	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ CasbinRuleModel = (*customCasbinRuleModel)(nil)

type (
	// CasbinRuleModel is an interface to be customized, add more methods here,
	// and implement the added methods in customCasbinRuleModel.
	CasbinRuleModel interface {
		casbinRuleModel
		RoleBoundToUser(ctx context.Context, userID int64, code string) (bool, error)
		ReadPolicySnapshot(ctx context.Context) (int64, []casbinauth.PolicyRule, error)
	}

	customCasbinRuleModel struct {
		*defaultCasbinRuleModel
	}
)

func (m *customCasbinRuleModel) RoleBoundToUser(ctx context.Context, userID int64, code string) (bool, error) {
	var bound bool
	err := m.QueryRowNoCacheCtx(ctx, &bound, "SELECT EXISTS(SELECT 1 FROM casbin_rule WHERE ptype='g' AND v0=? AND v1=?)", fmt.Sprintf("user:%d", userID), code)
	return bound, err
}

// 版本和规则必须来自同一数据库状态。持有版本行共享锁时，策略写事务无法提交。
func (m *customCasbinRuleModel) ReadPolicySnapshot(ctx context.Context) (int64, []casbinauth.PolicyRule, error) {
	var revision int64
	var rules []casbinauth.PolicyRule
	err := m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		if err := session.QueryRowCtx(ctx, &revision, "SELECT revision FROM sys_policy_state WHERE id=1 FOR SHARE"); err != nil {
			return err
		}
		var rows []struct {
			casbinauth.PolicyRule
			Id     int64 `db:"id"`
			Active bool  `db:"active"`
		}
		const query = "SELECT " + casbinauth.PolicyRowColumns + `,
 ((c.ptype='p' AND (r.status=1 AND r.deleted_at IS NULL OR u.status=1 AND u.deleted_at IS NULL)
   OR c.ptype='g' AND r.status=1 AND r.deleted_at IS NULL AND u.status=1 AND u.deleted_at IS NULL)
  AND (IF(c.ptype='p',c.v1,c.v2) IN ('*','dept:0') OR d.status=1 AND d.deleted_at IS NULL)) IS TRUE AS active
` + casbinauth.PolicyRowSource + `
LEFT JOIN sys_user u ON u.id=CAST(IF(c.v0 LIKE 'user:%',SUBSTRING(c.v0,6),'0') AS UNSIGNED) AND c.v0=CONCAT('user:',u.id)
LEFT JOIN sys_dept d ON d.id=CAST(IF(IF(c.ptype='p',c.v1,c.v2) LIKE 'dept:%',SUBSTRING(IF(c.ptype='p',c.v1,c.v2),6),'0') AS UNSIGNED)
 AND IF(c.ptype='p',c.v1,c.v2)=CONCAT('dept:',d.id)
ORDER BY c.id`
		if err := session.QueryRowsCtx(ctx, &rows, query); err != nil {
			return err
		}
		for _, row := range rows {
			if err := row.Validate(); err != nil {
				return fmt.Errorf("casbin_rule.id=%d: %w", row.Id, err)
			}
			if row.Active {
				rules = append(rules, row.PolicyRule)
			}
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	return revision, rules, nil
}

// NewCasbinRuleModel returns a model for the database table.
func NewCasbinRuleModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) CasbinRuleModel {
	return &customCasbinRuleModel{
		defaultCasbinRuleModel: &defaultCasbinRuleModel{
			CachedConn: newTransitionConn(conn, c, opts...),
			table:      "`casbin_rule`",
		},
	}
}
