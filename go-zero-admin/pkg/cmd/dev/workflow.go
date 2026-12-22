package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const frontendDir = "../go-zero-admin-react"

func callerPath(path string) (string, error) {
	if path == "" || strings.HasPrefix(path, "-") {
		return "", errors.New("请指定有效路径")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(os.Getenv("GOZERO_DEV_CALLER"), path)
	}
	return filepath.Abs(path)
}

func checkComposeVariants() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, files := range [][]string{{"compose.yaml", "compose.files.yaml", "compose.ai.yaml"}, {"go-zero-admin/docker-compose.yml"}} {
		args := []string{"compose"}
		if len(files) == 1 {
			for _, env := range []string{"go-zero-admin/.env.local", "go-zero-admin/.env.local.example"} {
				if _, err := os.Stat(filepath.Join("..", env)); err == nil {
					args = append(args, "--env-file", env)
					break
				}
			}
		}
		for _, path := range files {
			args = append(args, "-f", path)
		}
		cmd := exec.CommandContext(ctx, "docker", append(args, "config", "--quiet")...)
		cmd.Dir = ".."
		if cmd.Run() != nil {
			return fmt.Errorf("请核对 Compose 文件与环境配置 %s", strings.Join(files, ", "))
		}
	}
	fmt.Println("✓ 文件和 AI 扩展组合、平台 Compose 配置")
	return nil
}

func createExample(destination string) error {
	dir, err := callerPath(destination)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(dir); !os.IsNotExist(err) {
		return errors.New("示例目录必须不存在，已有文件不会覆盖")
	}
	if st, err := os.Stat(filepath.Dir(dir)); err != nil || !st.IsDir() {
		return errors.New("示例的父目录不存在")
	}
	if err = doctor(nil); err != nil {
		return err
	}
	if err = localDocker("."); err != nil {
		return err
	}
	if err = command("..", "node", ".github/scripts/test-migrations.mjs", "--device", dir); err != nil {
		return err
	}
	if err = command("..", "node", "examples/device/create.mjs", "--typecheck", dir); err != nil {
		return err
	}
	fmt.Printf("设备示例、类型、契约与权限检查通过。进入 %s，使用独立的项目名和空卷运行 docker compose -p gozero-device up -d --build --wait\n", dir)
	return nil
}

// 先校验完整范围，再交给唯一的生成入口。禁止隐式生成所有数据库表。
func generationPlan(args, modules []string) ([][]string, error) {
	if len(args) == 0 {
		return nil, errors.New("请显式指定范围，如 gen all api rpc:admin")
	}
	var plan [][]string
	seen := map[string]bool{}
	for _, name := range args {
		if seen[name] {
			return nil, fmt.Errorf("重复生成范围 %s", name)
		}
		seen[name] = true
		if name == "api" {
			continue
		}
		mod, ok := strings.CutPrefix(name, "rpc:")
		if !ok || !slices.Contains(modules, mod) {
			return nil, fmt.Errorf("未知生成范围 %s", name)
		}
		plan = append(plan, []string{"rpc", mod})
	}
	if seen["api"] {
		plan = append(plan, []string{"api"}, []string{"swagger"})
	}
	return plan, nil
}

func generateScope(args []string) error {
	modules, err := rpcModules()
	if err != nil {
		return err
	}
	plan, err := generationPlan(args, modules)
	if err != nil {
		return err
	}
	for _, step := range plan {
		if err = run(append([]string{"gen"}, step...)); err != nil {
			return err
		}
	}
	return nil
}

func checkIntegration(kind string) error {
	if kind != "permissions" {
		if err := checkGenerated(true, kind == "all"); err != nil {
			return err
		}
		if err := checkContract(); err != nil {
			return err
		}
	}
	if kind != "contract" {
		if err := command(".", "go", "test", "-mod=readonly", "-count=1", "./application/admin/api/internal/handler", "-run", "^TestProtectedRoutesHaveExplicitPermissionMapping$"); err != nil {
			return err
		}
		if err := command(frontendDir, "node", "--test", "scripts/pageRegistry.test.mjs"); err != nil {
			return err
		}
		return command(frontendDir, "node", "scripts/check-permissions.mjs")
	}
	return nil
}

func checkContract() error {
	raw, err := os.ReadFile(swagger)
	if err != nil {
		return err
	}
	client, err := clientSpec(raw)
	if err != nil {
		return err
	}
	data, err := json.Marshal(client)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "gozero-contract-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "client.json")
	if err = os.WriteFile(file, data, 0600); err != nil {
		return err
	}
	return command(frontendDir, "node", "scripts/check-contract.mjs", file)
}

func verifyAll() error {
	if err := script(".", "verify"); err != nil {
		return err
	}
	for _, op := range []string{"verify", "test"} {
		if err := command(frontendDir, "pnpm", op); err != nil {
			return err
		}
	}
	return checkIntegration("all")
}

func benchmarkCommand(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"quick", "database", "docker", "full", "compare"}, args[0]) {
		return errors.New(usage)
	}
	if args[0] != "quick" && args[0] != "compare" {
		if err := localDocker("."); err != nil {
			return err
		}
	}
	return command("..", "node", append([]string{".github/scripts/quickstart-benchmark.mjs"}, args...)...)
}
