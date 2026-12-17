package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/zeromicro/go-zero/core/conf"

	"go-zero-admin/pkg/dbschema"
)

type options struct {
	configFile string
	dir        string
	action     string
	version    int
	steps      int
	yes        bool
	business   bool
}

type migrationConfig struct {
	Mysql struct {
		DataSource string `json:"DataSource"`
	} `json:"Mysql"`
}

type migrateLogger struct{}

func (migrateLogger) Printf(format string, args ...interface{}) { log.Printf(format, args...) }

func (migrateLogger) Verbose() bool { return false }

func main() {
	opts, err := parseOptions(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := run(context.Background(), opts); err != nil {
		log.Fatal(err)
	}
}

func parseOptions(args []string) (options, error) {
	var opts options
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.StringVar(&opts.configFile, "f", "pkg/cmd/migrate/etc/migrate.yaml", "迁移配置文件")
	flags.Func("dir", "迁移文件目录，默认 data/db/migrations，业务迁移默认 data/db/business", func(dir string) error {
		if dir == "" {
			return errors.New("迁移文件目录不能为空")
		}
		opts.dir = dir
		return nil
	})
	flags.BoolVar(&opts.business, "business", false, "使用独立业务迁移记录，支持 status、preflight、up")
	flags.StringVar(&opts.action, "action", "", "执行动作（默认 status）：up、preflight、status、audit、down、force")
	flags.IntVar(&opts.version, "version", 0, "force 动作的目标版本")
	flags.IntVar(&opts.steps, "steps", 1, "down 动作的回退步数")
	flags.BoolVar(&opts.yes, "yes", false, "确认执行 down 或 force")
	action, args, err := splitAction(args)
	if err != nil {
		return opts, err
	}
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() != 0 || (action != "" && opts.action != "") {
		return opts, errors.New("只允许指定一个迁移动作")
	}
	if action != "" {
		opts.action = action
	}
	if opts.action == "" {
		opts.action = "status"
	}
	if opts.dir == "" {
		opts.dir = "data/db/migrations"
		if opts.business {
			opts.dir = "data/db/business"
		}
	}
	return opts, nil
}

func splitAction(args []string) (string, []string, error) {
	action := ""
	skipValue := false
	for i, arg := range args {
		if skipValue {
			skipValue = false
			continue
		}
		switch arg {
		case "-f", "-dir", "-action", "-version", "-steps", "--f", "--action", "--dir", "--steps", "--version":
			skipValue = true
			continue
		case "up", "preflight", "status", "audit", "down", "force":
			if action != "" {
				return "", nil, fmt.Errorf("只允许一个位置参数")
			}
			action = arg
			args = append(args[:i:i], args[i+1:]...)
			return action, args, nil
		}
	}
	return "", args, nil
}

func loadDataSource(configFile string) (string, error) {
	if dsn := os.Getenv("MYSQL_DATASOURCE"); dsn != "" {
		return dsn, nil
	}
	var cfg migrationConfig
	if err := conf.Load(configFile, &cfg, conf.UseEnv()); err != nil {
		return "", fmt.Errorf("读取迁移配置: %w", err)
	}
	if cfg.Mysql.DataSource == "" {
		return "", fmt.Errorf("Mysql.DataSource 不能为空，或通过 MYSQL_DATASOURCE 指定")
	}
	return cfg.Mysql.DataSource, nil
}

func run(ctx context.Context, opts options) error {
	if opts.business {
		return runBusiness(ctx, opts)
	}
	return runFramework(ctx, opts, dbschema.RequiredVersion, publishedSource)
}

func runFramework(ctx context.Context, opts options, target uint, load func(string, bool) (source.Driver, error)) error {
	switch opts.action {
	case "status", "preflight", "audit", "up":
	case "down", "force":
		if !opts.yes {
			return fmt.Errorf("%s 会修改数据库，必须显式指定 -yes", opts.action)
		}
		if opts.action == "force" && (opts.version < 2 || uint(opts.version) > target) {
			return fmt.Errorf("force 必须显式指定 -version，目标版本范围为 2 到 %d", target)
		}
	default:
		return fmt.Errorf("不支持的迁移动作: %s", opts.action)
	}
	if opts.configFile == "" {
		return fmt.Errorf("迁移配置文件不能为空")
	}
	if opts.dir == "" {
		return fmt.Errorf("迁移文件目录不能为空")
	}
	if opts.steps <= 0 {
		return fmt.Errorf("steps 必须大于 0")
	}
	dsn, err := loadDataSource(opts.configFile)
	if err != nil {
		return err
	}
	var sourceDriver source.Driver
	if opts.action == "status" || opts.action == "force" {
		// 诊断和修复版本号不执行 SQL，保留检查不完整目录的能力。
		sourceDriver, err = source.Open(fileURL(opts.dir))
	} else {
		sourceDriver, err = load(opts.dir, opts.action != "down")
	}
	if err != nil {
		return fmt.Errorf("打开迁移文件: %w", err)
	}
	plan, err := preflight(ctx, dsn, sourceDriver, opts, target)
	if err != nil || opts.action == "status" || opts.action == "preflight" || opts.action == "audit" {
		_ = sourceDriver.Close()
		return err
	}
	db, err := openMigrationDriver(dsn, plan)
	if err != nil {
		_ = sourceDriver.Close()
		return fmt.Errorf("初始化迁移驱动: %w", err)
	}
	m, err := migrate.NewWithInstance("file", sourceDriver, "mysql", db)
	if err != nil {
		_ = sourceDriver.Close()
		_ = db.Close()
		return fmt.Errorf("初始化迁移器: %w", err)
	}
	m.Log = migrateLogger{}
	defer func() {
		sourceErr, databaseErr := m.Close()
		if sourceErr != nil {
			log.Printf("关闭迁移文件失败: %v", sourceErr)
		}
		if databaseErr != nil {
			log.Printf("关闭数据库连接失败: %v", databaseErr)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	switch opts.action {
	case "up":
		err = m.Up()
		if errors.Is(err, migrate.ErrNoChange) {
			log.Printf("数据库已经是最新迁移版本")
			err = nil
		}
	case "down":
		err = m.Steps(-opts.steps)
	case "force":
		err = m.Force(opts.version)
	}
	if err != nil {
		return fmt.Errorf("执行迁移 %s 失败: %w", opts.action, err)
	}
	version, dirty, err := readVersion(ctx, dsn)
	if err != nil {
		return err
	}
	if version != plan.target || dirty {
		return fmt.Errorf("%s 后版本异常 version=%d dirty=%t，要求 version=%d dirty=false", opts.action, version, dirty, plan.target)
	}
	return printStatus(sourceDriver, version, dirty)
}

func printStatus(sourceDriver source.Driver, version uint, dirty bool) error {
	fmt.Printf("current_version=%d dirty=%t\n", version, dirty)
	current, err := sourceDriver.First()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取迁移清单: %w", err)
	}
	for {
		reader, identifier, readErr := sourceDriver.ReadUp(current)
		if errors.Is(readErr, os.ErrNotExist) {
			reader, identifier, readErr = sourceDriver.ReadDown(current)
		}
		if readErr != nil {
			return fmt.Errorf("读取迁移版本 %d: %w", current, readErr)
		}
		_ = reader.Close()
		state := "pending"
		if current == version && dirty {
			state = "dirty"
		} else if current <= version {
			state = "applied"
		}
		fmt.Printf("migration=%d state=%s source=%s\n", current, state, identifier)
		next, nextErr := sourceDriver.Next(current)
		if errors.Is(nextErr, os.ErrNotExist) {
			return nil
		}
		if nextErr != nil {
			return fmt.Errorf("读取下一迁移版本: %w", nextErr)
		}
		current = next
	}
}

func fileURL(dir string) string {
	return "file://" + filepath.ToSlash(dir)
}

func mysqlURL(dsn string) string {
	return "mysql://" + dsn
}
