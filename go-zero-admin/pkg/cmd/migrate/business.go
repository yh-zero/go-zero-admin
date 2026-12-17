package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-sql-driver/mysql"
	"go-zero-admin/pkg/dbschema"
)

type businessScript struct {
	name     string
	checksum string
	sql      []byte
}

var businessName = regexp.MustCompile(`^[0-9]{6}_[a-z][a-z0-9_]*\.up\.sql$`)

// 业务脚本按顺序从 1 开始，只追加。执行校验过的同一份内容，不在取得迁移锁后重新读取文件。
func businessScripts(dir string) ([]businessScript, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读取业务迁移目录: %w", err)
	}
	var scripts []businessScript
	for _, entry := range entries {
		name := entry.Name()
		if !strings.EqualFold(filepath.Ext(name), ".sql") {
			continue
		}
		if !businessName.MatchString(name) || !strings.HasPrefix(name, fmt.Sprintf("%06d_", len(scripts)+1)) {
			return nil, fmt.Errorf("业务迁移 %s 名称错误或版本不连续，应为 %06d_<名称>.up.sql", name, len(scripts)+1)
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(bytes.TrimSpace(body)) == 0 {
			return nil, fmt.Errorf("业务迁移 %s 不可读或为空", name)
		}
		scripts = append(scripts, businessScript{name, sqlHash(body), body})
	}
	return scripts, nil
}

// 首次只读查看、预检不建表。已执行的文件必须逐项匹配，防止两个分支用相同编号定义不同迁移。
func businessVersion(ctx context.Context, db *sql.DB, scripts []businessScript) (int, error) {
	rows, err := db.QueryContext(ctx, "SELECT version,file_name,checksum,dirty FROM business_schema_migrations ORDER BY version")
	if err != nil {
		var e *mysql.MySQLError
		if errors.As(err, &e) && e.Number == 1146 {
			return 0, nil
		}
		return 0, errors.New("读取 business_schema_migrations 失败")
	}
	defer rows.Close()
	applied := 0
	for rows.Next() {
		var version int
		var name, checksum string
		var dirty bool
		if err := rows.Scan(&version, &name, &checksum, &dirty); err != nil {
			return 0, errors.New("业务迁移记录无效")
		}
		if dirty {
			return 0, fmt.Errorf("业务迁移 version=%d dirty=true，请核对失败语句并恢复升级前备份", version)
		}
		if version != applied+1 || applied >= len(scripts) || name != scripts[applied].name || checksum != scripts[applied].checksum {
			return 0, fmt.Errorf("业务迁移 version=%d 编号不连续、脚本缺失或 SHA256 不符，拒绝重放", version)
		}
		applied++
	}
	if rows.Err() != nil {
		return 0, errors.New("读取业务迁移记录不完整")
	}
	return applied, nil
}

func runBusiness(ctx context.Context, opts options) (result error) {
	switch opts.action {
	case "status", "preflight", "up":
	default:
		return errors.New("业务迁移只支持 status、preflight 和 up，回退请追加修复脚本或恢复备份")
	}
	scripts, err := businessScripts(opts.dir)
	if err != nil {
		return err
	}
	dsn, err := loadDataSource(opts.configFile)
	if err != nil {
		return err
	}
	db, err := openPreflightDB(dsn)
	if err != nil {
		return errors.New("无法读取迁移数据库配置")
	}
	defer db.Close()
	version, dirty, err := readVersion(ctx, dsn)
	if err != nil {
		return err
	}
	applied, err := businessVersion(ctx, db, scripts)
	if err != nil {
		return err
	}
	fmt.Printf("framework_version=%d dirty=%t business_version=%d pending=%d\n", version, dirty, applied, len(scripts)-applied)
	if opts.action == "status" {
		return nil
	}
	if version != dbschema.RequiredVersion || dirty {
		return fmt.Errorf("请先升级框架到 version=%d 且 dirty=false", dbschema.RequiredVersion)
	}
	if opts.action == "preflight" || applied == len(scripts) {
		return nil
	}

	// 共用框架的 MySQL 迁移锁，只写业务历史表，避免两个迁移序列交错执行。
	driver, err := openMigrationDriver(dsn, migrationPlan{start: version, target: version})
	if err != nil {
		return fmt.Errorf("初始化业务迁移锁: %w", err)
	}
	defer driver.Close()
	if err := driver.Lock(); err != nil {
		return err
	}
	defer func() { result = errors.Join(result, driver.Unlock()) }()
	current, err := businessVersion(ctx, db, scripts)
	if err != nil {
		return err
	}
	if current != applied {
		return errMigrationStateChanged
	}
	if applied == 0 {
		if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS business_schema_migrations (
          version BIGINT UNSIGNED NOT NULL PRIMARY KEY, file_name VARCHAR(255) NOT NULL,
          checksum CHAR(64) NOT NULL, dirty BOOLEAN NOT NULL)`); err != nil {
			return errors.New("创建业务迁移记录失败")
		}
	}
	for i := applied; i < len(scripts); i++ {
		s := scripts[i]
		if _, err := db.ExecContext(ctx, "INSERT INTO business_schema_migrations(version,file_name,checksum,dirty) VALUES(?,?,?,1)", i+1, s.name, s.checksum); err != nil {
			return fmt.Errorf("登记业务迁移 %s 失败", s.name)
		}
		if err := driver.Run(bytes.NewReader(s.sql)); err != nil {
			// 驱动错误含原始 SQL，避免将业务数据写入日志。
			return fmt.Errorf("执行业务迁移 %s 失败，dirty=true", s.name)
		}
		// 回执与脚本使用同一条持锁连接。版本和摘要均由程序生成，驱动 Run 不接受参数。
		// 漏写 COMMIT 时回执也未提交，必须由另一连接确认可见后才允许执行后续 DDL。
		ack := fmt.Sprintf("UPDATE business_schema_migrations SET dirty=0 WHERE version=%d AND checksum='%s' AND dirty=1", i+1, s.checksum)
		if err := driver.Run(strings.NewReader(ack)); err != nil {
			return fmt.Errorf("业务迁移 %s 回执异常，请核对状态", s.name)
		}
		var clean bool
		if err := db.QueryRowContext(ctx, "SELECT dirty=0 AND file_name=? AND checksum=? FROM business_schema_migrations WHERE version=?", s.name, s.checksum, i+1).Scan(&clean); err != nil || !clean {
			return fmt.Errorf("业务迁移 %s 未确认提交，请检查事务和 dirty 状态", s.name)
		}
	}
	after, err := businessVersion(ctx, db, scripts)
	if err != nil {
		return err
	}
	if after != len(scripts) {
		return errMigrationStateChanged
	}
	fmt.Printf("business_version=%d pending=0\n", after)
	return nil
}
