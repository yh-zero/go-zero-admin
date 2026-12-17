// 生成 RPC 后核对已有入口。仅解析源码，允许尚未补齐业务实现的新模块先完成生成。
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "请通过 gen.ps1 rpc 指定模块。")
		os.Exit(1)
	}
	module := os.Args[1]
	dir := filepath.Join("application", module, "rpc")
	path := filepath.Join(dir, module+".go")
	generated := filepath.Join(dir, module+"pb", module+"_grpc.pb.go")
	if err := checkRegistrations(path, generated); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func checkRegistrations(entryPath, generatedPath string) error {
	fset := token.NewFileSet()
	entry, err := parser.ParseFile(fset, entryPath, nil, 0)
	if err != nil {
		return err
	}
	generated, err := parser.ParseFile(fset, generatedPath, nil, 0)
	if err != nil {
		return err
	}
	pb := importedName(entry, "go-zero-admin/"+filepath.ToSlash(filepath.Dir(generatedPath)))
	zrpc := importedName(entry, "github.com/zeromicro/go-zero/zrpc")
	registered := directCalls(entry, zrpc, pb)
	var missing []string
	count := 0
	for _, decl := range generated.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Register") || !strings.HasSuffix(fn.Name.Name, "Server") {
			continue
		}
		count++
		if registered[fn.Name.Name] != 1 {
			missing = append(missing, fn.Name.Name)
		}
	}
	if count == 0 {
		return fmt.Errorf("%s 未找到 gRPC 服务注册函数", generatedPath)
	}
	if len(missing) != 0 {
		return fmt.Errorf("%s 需在 main 的 zrpc.MustNewServer 回调中直接注册且仅注册一次：%s", entryPath, strings.Join(missing, "、"))
	}
	return nil
}

func importedName(file *ast.File, path string) string {
	for _, spec := range file.Imports {
		if target, err := strconv.Unquote(spec.Path.Value); err == nil && target == path {
			if spec.Name != nil {
				return spec.Name.Name
			}
			return filepath.Base(target)
		}
	}
	return ""
}

func selector(call *ast.CallExpr, pkg string) string {
	if s, ok := call.Fun.(*ast.SelectorExpr); ok {
		if id, ok := s.X.(*ast.Ident); ok && id.Name == pkg {
			return s.Sel.Name
		}
	}
	return ""
}

// 项目五个入口均在 main 内创建服务。注释、字符串、未调用的函数和条件注册不计入。
func directCalls(entry *ast.File, zrpc, pb string) map[string]int {
	registered := make(map[string]int)
	for _, decl := range entry.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "main" || fn.Body == nil {
			continue
		}
		for _, stmt := range fn.Body.List {
			assign, ok := stmt.(*ast.AssignStmt)
			if !ok || len(assign.Rhs) != 1 {
				continue
			}
			call, ok := assign.Rhs[0].(*ast.CallExpr)
			if !ok || selector(call, zrpc) != "MustNewServer" || len(call.Args) < 2 {
				continue
			}
			cb, ok := call.Args[1].(*ast.FuncLit)
			if !ok || len(cb.Type.Params.List) != 1 || len(cb.Type.Params.List[0].Names) != 1 {
				continue
			}
			server := cb.Type.Params.List[0].Names[0].Name
			for _, stmt := range cb.Body.List {
				expr, ok := stmt.(*ast.ExprStmt)
				if !ok {
					continue
				}
				reg, ok := expr.X.(*ast.CallExpr)
				if !ok || len(reg.Args) != 2 {
					continue
				}
				if id, ok := reg.Args[0].(*ast.Ident); ok && id.Name == server {
					registered[selector(reg, pb)]++
				}
			}
		}
	}
	return registered
}
