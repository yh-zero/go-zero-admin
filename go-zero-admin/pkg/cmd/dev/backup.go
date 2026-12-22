package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

const mysqlClient = `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; exec mysql --no-defaults --protocol=tcp -h127.0.0.1 -uroot --binary-mode --local-infile=0 -NB `
const mysqlDump = `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; exec mysqldump --no-defaults -uroot --single-transaction --quick --routines --events --triggers --hex-blob --no-tablespaces --set-gtid-purged=OFF --default-character-set=utf8mb4 --databases gozero_admin`

type snapshot struct {
	MySQL     string `json:"mysql"`
	Collation string `json:"collation,omitempty"`
	Framework string `json:"framework"`
	Business  string `json:"business"`
	Tables    string `json:"tables"`
	Counts    string `json:"counts"`
}

type manifest struct {
	Target    string    `json:"target"`
	Container string    `json:"container"`
	Database  string    `json:"database"`
	Created   time.Time `json:"created"`
	SHA256    string    `json:"sha256"`
	Snapshot  snapshot  `json:"snapshot"`
}

func backupCommand(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 1*time.Hour)
	defer cancel()
	if len(args) == 3 && args[0] == "backup" && args[1] == "--target" && (args[2] == "demo" || args[2] == "platform") {
		id, err := backupSource(args[2])
		if err != nil {
			return err
		}
		path, err := exportBackup(ctx, id, args[2], "../.tmp_local_db_backups")
		if err != nil {
			return err
		}
		fmt.Println("完整备份已保存，尚需验证恢复", path)
		return nil
	}
	if len(args) == 3 && args[0] == "verify-backup" && args[1] == "--file" {
		path, err := callerPath(args[2])
		if err != nil {
			return err
		}
		if err = verifyBackup(ctx, path, nil); err != nil {
			return err
		}
		fmt.Println("隔离恢复通过，校验和、表清单、迁移记录、权限与用户表行数一致，临时容器和卷已移除。")
		return nil
	}
	return errors.New("请使用 db backup --target demo|platform 或 db verify-backup --file <database.sql>")
}

// 只在容器里使用凭据，错误输出可能含有数据或 SQL，禁止透传。
func mysqlQuery(ctx context.Context, id, sql string) (string, error) {
	out, err := exec.CommandContext(ctx, "docker", "exec", id, "sh", "-ec", mysqlClient+`gozero_admin -e "$1"`, "mysql", sql).Output()
	if err != nil {
		return "", errors.New("MySQL 查询失败，请核对目标库、表和容器状态")
	}
	return strings.TrimSpace(string(out)), nil
}

func readSnapshot(ctx context.Context, id string) (snapshot, error) {
	const query = `SELECT VERSION(),@@collation_database;
 SELECT CONCAT(version,':',dirty) FROM schema_migrations ORDER BY version;
 SELECT CONCAT_WS(':',(SELECT COUNT(*) FROM sys_user),(SELECT COUNT(*) FROM sys_role),(SELECT COUNT(*) FROM sys_menu),(SELECT COUNT(*) FROM sys_api),(SELECT COUNT(*) FROM sys_permission),(SELECT COUNT(*) FROM sys_role_menu));
 SELECT table_name FROM information_schema.tables WHERE table_schema='gozero_admin' ORDER BY BINARY table_name`
	out, err := mysqlQuery(ctx, id, query)
	fields := strings.SplitN(out, "\n", 4)
	if err != nil || len(fields) != 4 || strings.Count(fields[2], ":") != 5 {
		return snapshot{}, errors.New("无法读取框架迁移、六张关键表和表清单，请核实目标库")
	}
	s := snapshot{Framework: fields[1], Counts: fields[2], Tables: fields[3]}
	s.MySQL, s.Collation, _ = strings.Cut(fields[0], "\t")
	if s.Collation == "" {
		return snapshot{}, errors.New("无法读取数据库默认排序规则")
	}
	if strings.Contains("\n"+s.Tables+"\n", "\nbusiness_schema_migrations\n") {
		s.Business, err = mysqlQuery(ctx, id, "SELECT version,dirty,file_name,checksum FROM business_schema_migrations ORDER BY version")
	}
	return s, err
}

func exportBackup(ctx context.Context, id, target, base string) (string, error) {
	before, err := readSnapshot(ctx, id)
	if err != nil {
		return "", err
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	now := time.Now().UTC()
	dir, err := os.MkdirTemp(base, target+"-"+now.Format("20060102T150405Z")+"-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "database.sql")
	partial := path + ".partial"
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	cmd := exec.CommandContext(ctx, "docker", "exec", id, "sh", "-ec", mysqlDump)
	cmd.Stdout = io.MultiWriter(f, sum)
	runErr := cmd.Run()
	closeErr := f.Close()
	if runErr != nil || closeErr != nil {
		return "", fmt.Errorf("导出未完成，请检查空间与容器，保留现场 %s", dir)
	}
	after, err := readSnapshot(ctx, id)
	if err != nil || before != after {
		return "", fmt.Errorf("导出期间表、迁移或关键记录发生变化或无法复核，请暂停写入后重试，保留现场 %s", dir)
	}
	m := manifest{target, id, "gozero_admin", now, hex.EncodeToString(sum.Sum(nil)), before}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600); err != nil {
		return "", err
	}
	if err = os.Rename(partial, path); err != nil {
		return "", err
	}
	return path, nil
}

func checkBackup(path string, f *os.File) (manifest, error) {
	var m manifest
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "manifest.json"))
	if err != nil || json.Unmarshal(raw, &m) != nil || m.Database != "gozero_admin" || m.Created.IsZero() || (m.Target != "demo" && m.Target != "platform") {
		return m, errors.New("请使用本工具生成的备份与同目录的原始 manifest.json")
	}
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err != nil || n == 0 || hex.EncodeToString(sum.Sum(nil)) != m.SHA256 {
		return m, errors.New("SQL 文件为空、读取失败或 SHA256 不符，已停止恢复")
	}
	_, err = f.Seek(0, io.SeekStart)
	return m, err
}

// 镜像和容器选项均来自仓库，绝不从备份读取命令、挂载或连接目标。
func withValidationDB(ctx context.Context, work func(string) error) (err error) {
	if err := localDocker("."); err != nil {
		return err
	}
	name := "gozero-restore-" + strings.ToLower(rand.Text()[:16])
	// 让 --databases 导出的建库语句决定字符集和排序规则，预建同名库会跳过该语句。
	args := []string{"create", "--name", name, "--network", "none", "--pull=never", "-e", "MYSQL_ROOT_PASSWORD",
		"mysql:9.7", "--innodb-buffer-pool-size=64M", "--skip-log-bin", "--event-scheduler=OFF", "--local-infile=0"}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = append(os.Environ(), "MYSQL_ROOT_PASSWORD="+rand.Text())
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("无法创建隔离库 %s，请确认本机已有 mysql:9.7", name)
	}
	id := strings.TrimSpace(string(out))
	if !containerID.MatchString(id) {
		return fmt.Errorf("临时容器 ID 异常，请检查 %s", name)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if exec.CommandContext(cleanup, "docker", "rm", "-fv", id).Run() != nil {
			err = errors.Join(err, fmt.Errorf("请核查临时容器及匿名卷清理情况 %s", name))
		}
	}()
	if exec.CommandContext(ctx, "docker", "start", id).Run() != nil {
		return errors.New("启动隔离 MySQL 失败")
	}
	ready, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		if exec.CommandContext(ready, "docker", "exec", id, "sh", "-ec", mysqlClient+`-e "SELECT 1"`).Run() == nil {
			return work(id)
		}
		select {
		case <-ready.Done():
			return errors.New("隔离 MySQL 就绪超时")
		case <-time.After(time.Second):
		}
	}
}

func restoreSQL(ctx context.Context, id string, r io.Reader) error {
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "sh", "-ec", mysqlClient)
	cmd.Stdin = r
	if cmd.Run() != nil {
		return errors.New("SQL 导入隔离库失败，请核对版本、备份完整性及空间")
	}
	return nil
}

func verifyBackup(ctx context.Context, path string, checkBusiness func(string) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	m, err := checkBackup(path, f)
	if err != nil {
		return err
	}
	return withValidationDB(ctx, func(id string) error {
		sum := sha256.New()
		if err := restoreSQL(ctx, id, io.TeeReader(f, sum)); err != nil {
			return err
		}
		if hex.EncodeToString(sum.Sum(nil)) != m.SHA256 {
			return errors.New("导入过程中 SQL 发生变化")
		}
		got, err := readSnapshot(ctx, id)
		if err != nil {
			return err
		}
		if m.Snapshot.Collation == "" {
			got.Collation = "" // 旧清单没有记录排序规则。
		}
		if got != m.Snapshot {
			return errors.New("恢复后 MySQL 版本、排序规则、迁移、表或关键记录数不符")
		}
		orphaned, err := mysqlQuery(ctx, id, `SELECT EXISTS(SELECT 1 FROM sys_role_menu x LEFT JOIN sys_menu m ON x.menu_id=m.id LEFT JOIN sys_role r ON x.role_id=r.id WHERE m.id IS NULL OR r.id IS NULL)
 OR EXISTS(SELECT 1 FROM sys_permission x LEFT JOIN sys_api a ON x.api_id=a.id LEFT JOIN sys_menu m ON x.menu_id=m.id WHERE m.id IS NULL OR a.id IS NULL)`)
		if err != nil || orphaned != "0" {
			return errors.New("恢复后角色菜单或菜单接口关联检查未通过")
		}
		if checkBusiness != nil {
			return checkBusiness(id)
		}
		return nil
	})
}
