package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"github.com/golang-migrate/migrate/v4/source"
	"go-zero-admin/pkg/casbinauth"
)

// 允许维护者用仅含历史迁移的目录回归旧版本；只有包含实际 000008 的升级才要求新规则。
func includesPolicyMigration(src source.Driver) (bool, error) {
	file, _, err := src.ReadUp(8)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	return true, nil
}

func policyPreflight(ctx context.Context, dsn string) error {
	db, err := openPreflightDB(dsn)
	if err != nil {
		return errors.New("无法读取迁移数据库配置")
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return errors.New("无法连接数据库进行策略预检")
	}
	defer tx.Rollback()
	// 与 000008 的 CHECK 相同的 MySQL 排序和字符匹配语义，包括软删除角色。
	roles, err := tx.QueryContext(ctx, `SELECT id FROM sys_role WHERE CHAR_LENGTH(code)=0 OR code='*'
OR code LIKE 'user:%' OR code LIKE 'role:%' OR code LIKE 'dept:%'
OR REGEXP_LIKE(code,'^[[:space:]]|[[:space:]]$|[[:cntrl:]]') ORDER BY id`)
	if err != nil {
		return errors.New("无法读取 sys_role 进行策略预检")
	}
	var issues []error
	for roles.Next() {
		var id uint64
		if err := roles.Scan(&id); err != nil {
			roles.Close()
			return errors.New("无法读取 sys_role.id")
		}
		issues = append(issues, fmt.Errorf("sys_role.id=%d: code 不符合主体编码约束", id))
	}
	if err := roles.Err(); err != nil {
		roles.Close()
		return errors.New("遍历 sys_role 失败")
	}
	if err := roles.Close(); err != nil {
		return errors.New("读取 sys_role 失败")
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+casbinauth.PolicyRowColumns+casbinauth.PolicyRowSource+" ORDER BY c.id")
	if err != nil {
		return errors.New("无法读取 casbin_rule 进行策略预检")
	}
	defer rows.Close()
	for rows.Next() {
		var id uint64
		var rule casbinauth.PolicyRule
		if err := rows.Scan(&id, &rule.Ptype, &rule.V0, &rule.V1, &rule.V2, &rule.V3, &rule.V4, &rule.V5); err != nil {
			return fmt.Errorf("无法读取 casbin_rule.id=%d 的策略字段", id)
		}
		if err := rule.Validate(); err != nil {
			issues = append(issues, fmt.Errorf("casbin_rule.id=%d: %w", id, err))
		}
	}
	if err := rows.Err(); err != nil {
		return errors.New("遍历 casbin_rule 失败")
	}
	return errors.Join(issues...)
}
