package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"go-zero-admin/pkg/dbschema"
)

type databaseStatus struct {
	Name            string `json:"name"`
	Version         *int   `json:"version"`
	Dirty           *bool  `json:"dirty"`
	ReleaseSchema   *bool  `json:"releaseSchema"`
	BusinessVersion *int   `json:"businessVersion"`
	BusinessDirty   *bool  `json:"businessDirty"`
	BusinessPending *int   `json:"businessPending"`
	Problem         string `json:"problem,omitempty"`
}

// 不使用宿主的迁移 DSN。凭据只由 MySQL 容器内的 shell 展开，查询经本地 socket 到已核实的库。
func (s *composeStack) query(sql string) (string, error) {
	const query = `MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql --no-defaults --protocol=socket -uroot -NB gozero_admin -e "$1"`
	out, err := stackDocker(s.dir, nil, "exec", s.containers["mysql"].ID, "sh", "-ec", query, "mysql", sql)
	return strings.TrimSpace(string(out)), err
}

func (s *composeStack) database() databaseStatus {
	db := databaseStatus{Name: "gozero_admin"}
	if s.containers["mysql"].State.Status != "running" {
		db.Problem = "MySQL 未运行，版本未知"
		return db
	}
	out, err := s.query("SELECT COUNT(*),MAX(version),MAX(dirty)," + dbschema.HasReleaseSchema +
		",EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='business_schema_migrations' AND table_type='BASE TABLE') FROM schema_migrations")
	var count, version, dirty, release, business int
	if n, _ := fmt.Sscan(out, &count, &version, &dirty, &release, &business); err != nil || n != 5 ||
		count != 1 || version < 0 || dirty < 0 || dirty > 1 || release < 0 || release > 1 || business < 0 || business > 1 {
		db.Problem = "框架版本未知，请核对 MySQL 连接及 schema_migrations 唯一记录"
		return db
	}
	db.Version, db.Dirty, db.ReleaseSchema = &version, new(dirty == 1), new(release == 1)
	var rows string
	if business == 1 {
		rows, err = s.query("SELECT version,dirty,file_name,checksum FROM business_schema_migrations ORDER BY version")
		if err != nil {
			db.Problem = "业务迁移记录读取失败"
			return db
		}
	}
	if err = db.checkBusiness(rows, "data/db/business"); err != nil {
		db.Problem = err.Error()
	}
	return db
}

var businessFilename = regexp.MustCompile(`^[0-9]{6}_[a-z][a-z0-9_]*\.up\.sql$`)

func (db *databaseStatus) checkBusiness(rows, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errors.New("业务迁移目录不可读")
	}
	var scripts []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.EqualFold(filepath.Ext(name), ".sql") {
			continue
		}
		if !businessFilename.MatchString(name) || !strings.HasPrefix(name, fmt.Sprintf("%06d_", len(scripts)+1)) {
			return errors.New("业务迁移命名或编号错误")
		}
		scripts = append(scripts, name)
	}
	applied := 0
	for row := range strings.Lines(rows) {
		fields := strings.Split(strings.TrimSpace(row), "\t")
		if len(fields) != 4 || fields[0] != strconv.Itoa(applied+1) || fields[1] != "0" && fields[1] != "1" {
			return errors.New("业务迁移记录无效或编号不连续")
		}
		applied++
		db.BusinessVersion = &applied
		if fields[1] == "1" {
			db.BusinessDirty = new(true)
			return errors.New("业务迁移 dirty，请核对失败 SQL 和升级前备份")
		}
		if applied > len(scripts) || fields[2] != scripts[applied-1] {
			return errors.New("已执行的业务脚本缺失或改名")
		}
		body, err := os.ReadFile(filepath.Join(dir, scripts[applied-1]))
		hash := sha256.Sum256(bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n")))
		if err != nil || len(bytes.TrimSpace(body)) == 0 || fmt.Sprintf("%x", hash) != fields[3] {
			return errors.New("业务脚本 SHA256 不符")
		}
	}
	db.BusinessVersion, db.BusinessDirty, db.BusinessPending = &applied, new(false), new(len(scripts)-applied)
	return nil
}

func (db databaseStatus) compatibility() string {
	switch {
	case db.Version == nil || db.Dirty == nil:
		return "框架版本未知，须先核对来源"
	case *db.Dirty:
		return "框架 dirty，需检查已执行的 SQL 并从备份恢复"
	case *db.Version == 2 && dbschema.RequiredVersion == 3:
		return "需确认 v1.0.0 来源并完成预检后单独升级框架"
	case *db.Version != dbschema.RequiredVersion || db.ReleaseSchema == nil || !*db.ReleaseSchema:
		return "版本或结构不兼容，禁止直接复用旧开发库或 force 改号"
	case db.Problem != "":
		return db.Problem
	case db.BusinessPending != nil && *db.BusinessPending > 0:
		return "有待执行的业务迁移，请单独预检并升级"
	default:
		return ""
	}
}
