package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

var moduleName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
var pathParam = regexp.MustCompile(`\{([a-zA-Z_][a-zA-Z_0-9]*)\}`)
var routePath = regexp.MustCompile(`^/[a-zA-Z0-9_:/.-]+$`)

func permissionPlan(module string) error {
	raw, err := os.ReadFile(swagger)
	if err != nil {
		return err
	}
	draft, err := permissionDraft(module, raw)
	if err == nil {
		fmt.Print(draft)
	}
	return err
}

// 只给出对应关系。路由无法推断授权范围，尤其不能把所有 GET 默认授权给页面。
func permissionDraft(module string, raw []byte) (string, error) {
	if !moduleName.MatchString(module) {
		return "", errors.New("模块名仅限小写英文开头、数字和下划线，最多 31 位")
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Paths) == 0 {
		return "", errors.New("请先生成有效的 Swagger")
	}
	prefix := "/v1/sys/" + module
	var rows []string
	for path, methods := range doc.Paths {
		if path != prefix && !strings.HasPrefix(path, prefix+"/") {
			continue
		}
		route := pathParam.ReplaceAllString(path, ":$1")
		if !routePath.MatchString(route) {
			return "", errors.New("路由需要手工核对")
		}
		for method := range methods {
			if !slices.Contains([]string{"get", "post", "put", "delete", "patch"}, method) {
				return "", errors.New("请手工确认路由方法")
			}
			rows = append(rows, strings.ToUpper(method)+" "+route)
		}
	}
	var b strings.Builder
	b.WriteString("只读注册草稿。先核对同名菜单、路径、权限码、保留 ID 和现有授权。\n")
	if len(rows) == 0 {
		b.WriteString("Swagger 尚无该模块。以下沿用设备示例，须先核对 .api。\n")
		for _, pattern := range []string{"GET %s/list", "GET %s/:id", "POST %s/create", "PUT %s/:id", "DELETE %s/:id/:version", "POST %s/export"} {
			rows = append(rows, fmt.Sprintf(pattern, prefix))
		}
	} else {
		slices.Sort(rows)
		b.WriteString("已存在接口，先检查种子和增量迁移，避免重复注册。\n")
	}
	fmt.Fprintf(&b, "sys_menu 页面 type=2 path=/sys/%s component=%s\n", module, module)
	b.WriteString("sys_api 方法与路径 → sys_permission 对应的页面或按钮（type=3）\n")
	actions := map[string]string{"GET /list": "页面", "GET /:id": "页面", "POST /create": "create", "PUT /:id": "update", "DELETE /:id/:version": "delete", "DELETE /:id": "delete", "POST /export": "export", "GET /export": "export"}
	for _, row := range rows {
		method, path, _ := strings.Cut(row, " ")
		action := actions[method+" "+strings.TrimPrefix(path, prefix)]
		switch action {
		case "":
			action = "待人工分配"
		case "页面":
		default:
			action = "sys:" + module + ":" + action
		}
		fmt.Fprintf(&b, "%s → %s\n", row, action)
	}
	b.WriteString("按 examples/device 的业务迁移注册，单独审批角色授权。同步前端页面注册与按钮预检，核对服务端数据范围并执行 check permissions。\n")
	return b.String(), nil
}
