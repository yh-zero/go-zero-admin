package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const swagger = "data/api/generated/admin.json"

// 从空目录生成，避免 goctl 跳过目标文件，也能发现定义中已删除的服务残留。
func checkGenerated(api, rpc bool) error {
	dir, err := os.MkdirTemp("", "gozero-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	files := []string{"go.mod", "go.sum", "data/scripts/gen.ps1"}
	if api {
		files = append(files, "application/admin/api/desc")
	}
	var modules []string
	if rpc {
		files = append(files, "test/rpc-registration")
		modules, err = rpcModules()
		if err != nil {
			return err
		}
		for _, name := range modules {
			root := filepath.Join("application", name, "rpc")
			files = append(files, filepath.Join(root, "desc"), filepath.Join(root, name+".go"))
		}
	}
	for _, name := range files {
		target := filepath.Join(dir, name)
		entry, err := os.Stat(name)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if err = os.CopyFS(target, os.DirFS(name)); err != nil {
				return err
			}
		} else {
			if err = os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			if err = os.WriteFile(target, data, 0600); err != nil {
				return err
			}
		}
	}
	if api {
		for _, op := range []string{"api", "swagger"} {
			if err := script(dir, "gen", op); err != nil {
				return err
			}
		}
	}
	for _, module := range modules {
		if err := script(dir, "gen", "rpc", module); err != nil {
			return fmt.Errorf("核对 %s RPC：%w", module, err)
		}
	}
	return compareGenerated(".", dir, api, rpc)
}

// 每个服务只生成一次。即使入口被删除也要报错，其他被引用的 proto 随 desc 一起复制。
func rpcModules() ([]string, error) {
	roots, err := filepath.Glob("application/*/rpc")
	if err != nil || len(roots) == 0 {
		return nil, fmt.Errorf("缺少 RPC 模块")
	}
	var names []string
	for _, root := range roots {
		name := filepath.Base(filepath.Dir(root))
		entry := filepath.Join(root, "desc", name+".proto")
		if _, err := os.Stat(entry); err != nil {
			return nil, fmt.Errorf("缺少 RPC 入口：%w", err)
		}
		names = append(names, name)
	}
	return names, nil
}

func compareGenerated(workspace, dir string, api, rpc bool) error {
	paths := map[string]bool{}
	if api {
		paths[swagger] = true
		paths["application/admin/api/internal/handler/routes.go"] = true
		paths["application/admin/api/internal/types/types.go"] = true
	}
	if rpc {
		// 用两边的并集检查新增和删除，手写逻辑、入口及测试不在严格生成物范围内。
		for _, base := range []string{workspace, dir} {
			err := fs.WalkDir(os.DirFS(base), "application", func(name string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !d.IsDir() && strings.Contains(name, "/rpc/") && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") &&
					(strings.HasSuffix(name, ".pb.go") || strings.Contains(name, "/rpc/client/") || strings.Contains(name, "/rpc/internal/server/") && strings.HasSuffix(name, "_server.go")) {
					paths[name] = true
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	var changed []string
	for path := range paths {
		a, err1 := generated(workspace, path)
		b, err2 := generated(dir, path)
		if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
			changed = append(changed, path)
		}
	}
	if len(changed) > 0 {
		sort.Strings(changed)
		return fmt.Errorf("生成物不一致，请核对来源与 gen.ps1 输出\n%s", strings.Join(changed, "\n"))
	}
	fmt.Printf("已复核 %d 份生成物\n", len(paths))
	return nil
}

func generated(dir, path string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil {
		return nil, err
	}
	if path != swagger {
		return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), nil
	}
	var doc map[string]any
	if err = json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	delete(doc, "x-date")
	return json.Marshal(doc)
}
