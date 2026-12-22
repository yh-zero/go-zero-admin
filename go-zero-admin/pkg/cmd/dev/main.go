// 在后端模块目录运行。生成与校验复用项目脚本，不复制 goctl 参数。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const usage = `仓库根目录 ./dev.ps1 或 sh dev.sh，后端目录 go run ./pkg/cmd/dev <命令>
  doctor [backend|frontend|docker]   检查工具与版本，不安装依赖
  example device <新目录>             在独立目录生成并验证设备示例
  gen api|swagger|rpc <模块>|model <模块> <表>  运行 gen.ps1，model 使用 MODEL_DSN
  gen all api [rpc:admin ...]         生成指定范围，api 同步生成 Swagger
  check [api|rpc|models]             在临时副本比对生成物，models 需隔离库
  check contract|permissions|all     前后端契约、权限关联或全部静态检查
  permissions plan <模块>            预览注册草稿，不写入数据库
  spec                               从已生成的 Swagger 输出客户端说明
  verify [all]                       后端自检，all 增加前端与跨端检查
  build [api admin-rpc ...]          构建指定 Linux 服务，省略时构建全部
  db status|preflight [-business]    只读查看版本或预检
  db audit                          只读核对框架菜单与授权
  db backup --target demo|platform   完整备份到本机忽略目录
  db verify-backup --file <SQL>       在临时 MySQL 中验证备份
  status [--target demo|platform] [--json]
  up demo [--build] [--files] [--ai] | up platform [--build]
  stop demo|platform                 停止对应开发栈，保留数据卷
  upgrade plan --target demo|platform 只读评估当前检出版本
  bench quick|database|docker|full [选项]
  bench compare <基线> <候选> [选项]`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(usage)
		return nil
	}
	if _, err := os.Stat("data/scripts/gen.ps1"); err != nil {
		return errors.New("请在 go-zero-admin 后端目录运行")
	}
	op, args := args[0], args[1:]
	switch op {
	case "doctor":
		return doctor(args)
	case "status":
		return statusCommand(args)
	case "up", "stop":
		return stackCommand(op, args)
	case "upgrade":
		if len(args) > 0 && args[0] == "plan" {
			return upgradePlan(args[1:])
		}
	case "example":
		if len(args) == 2 && args[0] == "device" {
			return createExample(args[1])
		}
	case "permissions":
		if len(args) == 2 && args[0] == "plan" {
			return permissionPlan(args[1])
		}
	case "bench":
		return benchmarkCommand(args)
	case "verify", "build":
		if op == "verify" && len(args) == 1 && args[0] == "all" {
			return verifyAll()
		}
		if op == "verify" && len(args) > 0 {
			break
		}
		if op == "build" {
			op = "build-images"
		}
		return script(".", op, args...)
	case "db":
		if len(args) > 0 && (args[0] == "backup" || args[0] == "verify-backup") {
			return backupCommand(args)
		}
		if len(args) == 0 {
			args = []string{"status"}
		}
		if len(args) > 2 || (len(args) == 2 && (args[1] != "-business" || args[0] == "audit")) {
			break
		}
		switch args[0] {
		case "status", "preflight", "audit":
			return command(".", "go", append([]string{"run", "-mod=readonly", "./pkg/cmd/migrate"}, args...)...)
		}
	case "gen":
		if len(args) == 0 {
			break
		}
		if args[0] == "all" {
			return generateScope(args[1:])
		}
		if err := script(".", "gen", args...); err != nil {
			return err
		}
		if args[0] != "swagger" {
			return nil
		}
		return writeSpec()
	case "spec":
		if len(args) == 0 {
			return writeSpec()
		}
	case "check":
		if len(args) == 1 && (args[0] == "contract" || args[0] == "permissions" || args[0] == "all") {
			return checkIntegration(args[0])
		}
		if len(args) == 1 && args[0] == "models" {
			return script(".", "gen", "check-models")
		}
		if len(args) == 0 {
			return checkGenerated(true, true)
		}
		if len(args) == 1 && (args[0] == "api" || args[0] == "rpc") {
			return checkGenerated(args[0] == "api", args[0] == "rpc")
		}
	}
	return errors.New(usage)
}

func shell() string {
	if _, err := exec.LookPath("pwsh"); err != nil && runtime.GOOS == "windows" {
		return "powershell"
	}
	return "pwsh"
}

func script(dir, name string, args ...string) error {
	flags := []string{"-NoProfile", "-NonInteractive", "-File", filepath.Join("data", "scripts", name+".ps1")}
	return command(dir, shell(), append(flags, args...)...)
}

func command(dir, name string, args ...string) error {
	ctx := context.Background()
	if name == "docker" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if dir != "." && name == shell() {
		tmp := filepath.Join(dir, ".tmp")
		if err := os.MkdirAll(tmp, 0700); err != nil {
			return err
		}
		cmd.Env = append(os.Environ(), "GOWORK=", "TMP="+tmp, "TEMP="+tmp, "TMPDIR="+tmp)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s 执行失败: %w", name, err)
	}
	return nil
}

func doctor(args []string) error {
	if len(args) > 1 {
		return errors.New(usage)
	}
	group := ""
	if len(args) > 0 {
		group = args[0]
	}
	if group != "" && group != "backend" && group != "frontend" && group != "docker" {
		return errors.New(usage)
	}
	var missing []string
	check := func(dir, name, want string, flags ...string) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, flags...)
		cmd.Dir = dir
		out, err := cmd.Output()
		got := strings.TrimSpace(string(out))
		if err != nil || !satisfies(got, want) {
			missing = append(missing, name)
			fmt.Printf("× %s 未就绪，要求 %s\n", name, want)
			return
		}
		if len(flags) > 1 && flags[0] == "compose" && flags[1] == "-f" {
			fmt.Println("✓ 基础版配置")
			return
		}
		if flags[0] == "compose" {
			name = "docker compose"
		}
		if flags[0] == "list" {
			name = "go-zero"
		}
		fmt.Printf("✓ %s %s\n", name, strings.TrimPrefix(got, name+" "))
	}
	if group == "" || group == "backend" {
		mod, err := os.ReadFile("go.mod")
		if err != nil {
			return err
		}
		release := regexp.MustCompile(`(?m)^go ([\d.]+)`).FindSubmatch(mod)
		if len(release) != 2 {
			return errors.New("go.mod 缺少 Go 版本")
		}
		check(".", "go", ">="+string(release[1]), "version")
		framework := regexp.MustCompile(`(?m)^\s*(?:require\s+)?github\.com/zeromicro/go-zero\s+v([^\s]+)`).FindSubmatch(mod)
		if len(framework) != 2 {
			return errors.New("go.mod 缺少 go-zero 版本")
		}
		check(".", "go", string(framework[1]), "list", "-mod=readonly", "-m", "-f",
			"{{if .Replace}}{{.Replace.Version}}{{else}}{{.Version}}{{end}}", "github.com/zeromicro/go-zero")
		check(".", shell(), ">=5.1", "-NoProfile", "-Command", "'{0}.{1}' -f $PSVersionTable.PSVersion.Major,$PSVersionTable.PSVersion.Minor")
		gen, err := os.ReadFile("data/scripts/gen.ps1")
		if err != nil {
			return err
		}
		tools := regexp.MustCompile(`Assert-ToolVersion ([a-z-]+) '([\d.]+)'`).FindAllSubmatch(gen, -1)
		if len(tools) < 4 {
			return errors.New("gen.ps1 工具版本清单不完整")
		}
		for _, tool := range tools {
			check(".", string(tool[1]), string(tool[2]), "--version")
		}
		if err := command(".", "goctl", "api", "validate", "--api", "application/admin/api/desc/admin.api"); err != nil {
			missing = append(missing, "admin.api 校验失败")
		} else {
			fmt.Println("✓ admin.api")
		}
		for _, path := range []string{"../.ai-context/go-zero/00-instructions.md", "../.ai-context/zero-skills/SKILL.md"} {
			if _, err := os.Stat(path); err != nil {
				missing = append(missing, path+" 请初始化子模块")
			} else {
				fmt.Println("✓", filepath.Base(filepath.Dir(path)), "子模块")
			}
		}
	}
	if group == "" || group == "frontend" {
		const front = "../go-zero-admin-react"
		raw, err := os.ReadFile(front + "/package.json")
		if err != nil {
			return err
		}
		var pkg struct {
			PackageManager string
			Engines        struct{ Node string }
		}
		if err = json.Unmarshal(raw, &pkg); err != nil {
			return err
		}
		check(front, "node", pkg.Engines.Node, "--version")
		check(front, "pnpm", strings.TrimPrefix(pkg.PackageManager, "pnpm@"), "--version")
		if _, err := os.Stat(filepath.Join(front, "node_modules", "typescript", "package.json")); err != nil {
			missing = append(missing, "前端依赖，请在 go-zero-admin-react 中执行 pnpm install --frozen-lockfile")
		}
	}
	if group == "" || group == "docker" {
		check(".", "docker", "可用", "version", "--format", "{{.Server.Version}}")
		check(".", "docker", ">=2.24", "compose", "version", "--short")
		check("..", "docker", "admin-rpc", "compose", "-f", "compose.yaml", "config", "--services")
		if err := checkComposeVariants(); err != nil {
			missing = append(missing, err.Error())
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("请检查 %s", strings.Join(missing, ", "))
	}
	return nil
}

func satisfies(got, want string) bool {
	if want == "可用" {
		return got != ""
	}
	for _, part := range strings.Fields(got) {
		v := strings.TrimPrefix(strings.TrimPrefix(part, "go"), "v")
		switch {
		case strings.HasPrefix(want, ">="):
			if version.Compare("go"+v, "go"+want[2:]) >= 0 {
				return true
			}
		case strings.HasPrefix(want, "^"):
			if version.Lang("go"+v) == "go"+want[1:] || strings.HasPrefix(v, want[1:]+".") {
				return true
			}
		case v == want:
			return true
		}
	}
	return false
}
