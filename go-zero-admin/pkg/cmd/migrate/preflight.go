package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/golang-migrate/migrate/v4/source"
	"go-zero-admin/pkg/casbinauth"
	"go-zero-admin/pkg/dbschema"
)

// 迁移驱动初始化会创建版本表。只读诊断和所有升级前检查均绕开该驱动。
func readVersion(ctx context.Context, dsn string) (uint, bool, error) {
	db, err := openPreflightDB(dsn)
	if err != nil {
		return 0, false, errors.New("无法读取迁移数据库配置")
	}
	defer db.Close()
	var count uint
	var version sql.Null[uint]
	var dirty sql.NullBool
	var hasReleaseSchema bool
	err = db.QueryRowContext(ctx, "SELECT COUNT(*), MAX(version), MAX(dirty), "+dbschema.HasReleaseSchema+" FROM schema_migrations").Scan(&count, &version, &dirty, &hasReleaseSchema)
	if err != nil {
		return 0, false, errors.New("无法读取 schema_migrations，请核对连接、权限和版本基线")
	}
	if count != 1 {
		return 0, false, fmt.Errorf("schema_migrations 应有且仅有一条记录，实际 %d 条", count)
	}
	if !version.Valid || !dirty.Valid {
		return 0, false, errors.New("版本和 dirty 标记不能为空")
	}
	if version.V == 3 && !dirty.Bool && !hasReleaseSchema {
		return 0, false, errors.New("version=3 但缺少 ai_connection 表，可能是旧开发库，请核对数据库来源，禁止强改版本")
	}
	return version.V, dirty.Bool, nil
}

type migrationPlan struct {
	start   uint
	dirty   bool
	target  uint
	recheck func() error
}

func preflight(ctx context.Context, dsn string, src source.Driver, opts options, target uint) (migrationPlan, error) {
	version, dirty, err := readVersion(ctx, dsn)
	if err != nil {
		return migrationPlan{}, err
	}
	plan := migrationPlan{start: version, dirty: dirty, target: target}
	if opts.action == "status" {
		return plan, printStatus(src, version, dirty)
	}
	if version < 2 || version > target {
		return plan, fmt.Errorf("当前版本 %d 不在支持范围 2 到 %d 内", version, target)
	}
	if opts.action == "force" {
		plan.target = uint(opts.version)
		if plan.target == 3 {
			// 修复版本标记不会建表，须在写入前及持锁后排除同号旧开发库。
			plan.recheck = func() error {
				db, err := openPreflightDB(dsn)
				if err != nil {
					return errors.New("无法读取迁移数据库配置")
				}
				defer db.Close()
				var valid bool
				if err := db.QueryRowContext(ctx, "SELECT "+dbschema.HasReleaseSchema).Scan(&valid); err != nil || !valid {
					return errors.New("无法确认 ai_connection 表，拒绝强制标记版本 3")
				}
				return nil
			}
			return plan, plan.recheck()
		}
		return plan, nil
	}
	if dirty {
		return plan, fmt.Errorf("无法执行 %s，当前 version=%d dirty=true", opts.action, version)
	}
	switch opts.action {
	case "audit":
		if err := checkSeeds(ctx, dsn, version, version, true); err != nil {
			return plan, err
		}
		fmt.Printf("audit=ok current_version=%d\n", version)
		return plan, nil
	case "down":
		plan.target, err = downTarget(src, version, opts.steps)
	default:
		err = checkSource(src, version, target)
	}
	if err != nil {
		return plan, err
	}
	// 锁外预检不写数据库，锁内再查一次，避免排队时种子或授权已被修改。
	end := plan.target
	plan.recheck = func() error {
		if err := checkSeeds(ctx, dsn, version, end, false); err != nil {
			return err
		}
		if opts.action != "down" && target >= 3 {
			if err := policyPreflight(ctx, dsn); err != nil {
				return fmt.Errorf("权限策略预检失败: %w", err)
			}
		}
		return nil
	}
	if err := plan.recheck(); err != nil {
		return plan, err
	}
	fmt.Printf("preflight=ok current_version=%d target_version=%d\n", version, end)
	return plan, nil
}

// golang-migrate 会跳过缺号版本，并把缺少 down 的迁移视为空操作。先核对整段回退链。
func downTarget(src source.Driver, current uint, steps int) (uint, error) {
	if current <= 2 || steps <= 0 || uint(steps) > current-2 {
		return 0, errors.New("回退步数必须为正且不能越过初始化基线 version=2")
	}
	target := current - uint(steps)
	for v := current; v > target; v-- {
		prev, err := src.Prev(v)
		if err != nil || prev != v-1 {
			return 0, fmt.Errorf("回退版本 %d 缺少连续的前一版本 %d", v, v-1)
		}
		file, _, err := src.ReadDown(v)
		if err != nil {
			return 0, fmt.Errorf("无法打开版本 %d 的回退脚本: %w", v, err)
		}
		body, err := io.ReadAll(file)
		if err = errors.Join(err, file.Close()); err != nil {
			return 0, fmt.Errorf("无法读取版本 %d 的回退脚本: %w", v, err)
		}
		if len(bytes.TrimSpace(body)) == 0 {
			return 0, fmt.Errorf("版本 %d 的回退脚本为空", v)
		}
	}
	return target, nil
}

// golang-migrate 允许跳号和只有 down 的迁移，须先确认待升级区间每一步都能读到 up。
func checkSource(src source.Driver, current, target uint) error {
	for v := current; v <= target; v++ {
		file, _, err := src.ReadUp(v)
		if v == current && errors.Is(err, os.ErrNotExist) {
			file, _, err = src.ReadDown(v)
		}
		if err != nil {
			return fmt.Errorf("迁移源无法读取版本 %d: %w", v, err)
		}
		_ = file.Close()
	}
	if next, err := src.Next(target); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return fmt.Errorf("检查迁移目标: %w", err)
		}
		return fmt.Errorf("迁移源版本 %d 超过目标版本 %d", next, target)
	}
	return nil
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
	// 与角色编码 CHECK 使用相同的 MySQL 排序和字符匹配语义，包括软删除角色。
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
