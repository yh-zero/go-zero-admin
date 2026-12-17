package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorVersions(t *testing.T) {
	for _, tc := range []struct {
		got, want string
		ok        bool
	}{
		{"v24.12.0", "^24", true}, {"v124.0.0", "^24", false}, {"go version go1.27.3 linux/amd64", ">=1.27.0", true},
		{"v2.23.10", ">=2.24", false}, {"v5.0.1", ">=2.24", true}, {"libprotoc 3.19.40", "3.19.4", false},
	} {
		if satisfies(tc.got, tc.want) != tc.ok {
			t.Errorf("%s 与 %s 匹配有误", tc.got, tc.want)
		}
	}
}

func TestClientProtocol(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("../../..", swagger))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := clientSpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(object)
	op := func(path, method string) object { return paths[path].(object)[method].(object) }
	success := func(path, method string) object {
		return op(path, method)["responses"].(object)["200"].(object)["schema"].(object)
	}
	for _, route := range []string{"/ping", "/ready", "/v1/sys/auth/login", "/v1/app/auth/login"} {
		method := "get"
		if strings.HasSuffix(route, "login") {
			method = "post"
		}
		if op(route, method)["security"] == nil {
			t.Fatal("公开接口意外要求令牌", route)
		}
		fields := success(route, method)["properties"].(object)
		if fields["code"] == nil || fields["msg"] == nil || fields["result"] == nil {
			t.Fatal("缺少统一信封", route)
		}
	}
	if doc["security"] == nil || op("/v1/sys/user/list", "get")["security"] != nil || op("/ready", "get")["responses"].(object)["503"] == nil {
		t.Fatal("健康检查或鉴权描述错误")
	}
	if success("/v1/sys/export/tasks/{id}/download", "get")["type"] != "file" || success("/v1/sys/audit/export", "post")["type"] != "file" || success("/v1/sys/ai/messages/stream", "post")["type"] != "string" {
		t.Fatal("特殊响应描述错误")
	}
	data, err := json.Marshal(op("/v1/sys/file/upload-multipart", "post"))
	if err != nil || !strings.Contains(string(data), "multipart/form-data") || !strings.Contains(string(data), `"type":"file"`) {
		t.Fatal("缺少文件表单")
	}
	if _, err = clientSpec([]byte("{}")); err == nil {
		t.Fatal("不应接受空协议")
	}
}

func TestGeneratedComparison(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(swagger)), 0755); err != nil {
		t.Fatal(err)
	}
	read := func(content string) string {
		if err := os.WriteFile(filepath.Join(dir, swagger), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		data, err := generated(dir, swagger)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	a := read(`{"x-date":"a","paths":{}}`)
	if a != read(`{"paths":{},"x-date":"b"}`) || a == read(`{"paths":{"/other":{}}}`) {
		t.Fatal("只允许忽略时间和序列化差异")
	}
}
