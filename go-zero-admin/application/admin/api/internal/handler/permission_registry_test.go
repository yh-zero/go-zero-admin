package handler

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var routePrefixPattern = regexp.MustCompile(`rest\.WithPrefix\("([^"]+)"\)`)
var routeMethodPattern = regexp.MustCompile(`Method:\s+http\.Method(\w+)`)
var routePathPattern = regexp.MustCompile(`Path:\s+"([^"]+)"`)
var permissionInsertPattern = regexp.MustCompile("(?s)INSERT(?: IGNORE)? INTO \x60sys_permission\x60.*?;")
var permissionRowPattern = regexp.MustCompile(`\((\d+),(\d+)\)`)
var apiRowPattern = regexp.MustCompile(`\((\d+),'[^']*','(GET|POST|PUT|DELETE)','([^']+)'`)

type routeKey struct{ method, path string }

func TestProtectedRoutesHaveExplicitPermissionMapping(t *testing.T) {
	routesRaw, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	sqlRaw, err := os.ReadFile("../../../../../data/db/init/mysql-all.sql")
	if err != nil {
		t.Fatal(err)
	}
	apiByID := map[int64]routeKey{}
	for _, match := range apiRowPattern.FindAllStringSubmatch(string(sqlRaw), -1) {
		id, _ := strconv.ParseInt(match[1], 10, 64)
		apiByID[id] = routeKey{method: match[2], path: match[3]}
	}
	mapped := map[int64]bool{}
	for _, block := range permissionInsertPattern.FindAllString(string(sqlRaw), -1) {
		for _, row := range permissionRowPattern.FindAllStringSubmatch(block, -1) {
			apiID, _ := strconv.ParseInt(row[2], 10, 64)
			mapped[apiID] = true
		}
	}
	public := map[string]bool{
		"GET /ping": true, "GET /ready": true, "GET /v1/sys/auth/captcha": true,
		"POST /v1/sys/auth/login": true, "POST /v1/sys/auth/refresh": true,
		"GET /v1/app/auth/options": true, "POST /v1/app/auth/register": true,
		"POST /v1/app/auth/login": true, "POST /v1/app/auth/refresh": true, "POST /v1/app/auth/email-code": true,
	}
	own := map[string]bool{
		"GET /v1/sys/auth/sessions": true, "GET /v1/sys/auth/security-events": true,
		"GET /v1/sys/dept/my": true, "POST /v1/sys/auth/logout": true, "POST /v1/sys/user/password/change": true,
		"GET /v1/sys/menu/my": true, "GET /v1/sys/menu/my/perm-codes": true, "DELETE /v1/sys/auth/sessions/:id": true,
		"GET /v1/app/profile": true, "PUT /v1/app/profile": true, "GET /v1/app/membership": true,
		"GET /v1/app/feedback": true, "POST /v1/app/feedback": true, "POST /v1/app/auth/logout": true,
		"GET /v1/sys/notification/my": true, "POST /v1/sys/notification/my/read": true,
	}
	for _, block := range strings.Split(string(routesRaw), "server.AddRoutes(")[1:] {
		prefix := ""
		if match := routePrefixPattern.FindStringSubmatch(block); len(match) > 0 {
			prefix = match[1]
		}
		body := block
		if index := strings.Index(body, "rest.WithPrefix("); index >= 0 {
			body = body[:index]
		}
		methods := routeMethodPattern.FindAllStringSubmatch(body, -1)
		paths := routePathPattern.FindAllStringSubmatch(body, -1)
		if len(methods) != len(paths) {
			t.Fatalf("路由方法与路径数量不一致: prefix=%s", prefix)
		}
		for i, method := range methods {
			methodName := strings.ToUpper(method[1])
			fullPath := strings.TrimSuffix(prefix+paths[i][1], "/")
			key := methodName + " " + fullPath
			if public[key] || own[key] || strings.HasPrefix(fullPath, "/v1/sys/tenant/") || fullPath == "/v1/sys/permission/check" || fullPath == "/v1/sys/api/sync" {
				continue
			}
			found := false
			for id, route := range apiByID {
				if route.method == methodName && route.path == fullPath && mapped[id] {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("缺少 sys_permission 映射: %s", key)
			}
		}
	}
	for id := range mapped {
		if _, ok := apiByID[id]; !ok {
			t.Errorf("sys_permission 引用了未知 api_id: %d", id)
		}
	}
}
