package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestClientRequestParameters(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("../../..", swagger))
	if err != nil {
		t.Fatal(err)
	}
	var original object
	if err := json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	doc, err := clientSpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range original["paths"].(object) {
		for method, source := range item.(object) {
			op := doc["paths"].(object)[path].(object)[method].(object)
			params, _ := op["parameters"].([]any)
			actual := map[string]object{}
			for _, value := range params {
				p := value.(object)
				key := p["in"].(string) + ":" + p["name"].(string)
				if actual[key] != nil {
					t.Errorf("%s %s 重复参数 %s", method, path, key)
				}
				actual[key] = p
				if method == "get" && p["in"] == "body" {
					t.Errorf("GET %s 仍要求请求体", path)
				}
				if path == "/v1/sys/audit/export" && p["in"] == "formData" {
					t.Errorf("审计导出仍混用表单和 JSON 字段 %s", key)
				}
			}
			before, _ := source.(object)["parameters"].([]any)
			for _, value := range before {
				p := value.(object)
				if method == "get" && p["in"] == "body" || path == "/v1/sys/audit/export" && p["in"] == "formData" {
					continue
				}
				if method == "delete" && (path == "/v1/sys/ai/apps/{id}" || path == "/v1/sys/ai/connections/{id}") && p["name"] == "version" {
					p["in"] = "query"
				}
				key := p["in"].(string) + ":" + p["name"].(string)
				if !reflect.DeepEqual(actual[key], p) {
					t.Errorf("%s %s 参数 %s 丢失或被更改", method, path, key)
				}
			}
		}
	}
}

func TestClientDeleteVersion(t *testing.T) {
	const path = "/v1/sys/ai/apps/{id}"
	const id = `{"name":"id","in":"path","type":"integer","required":true}`
	const version = `{"name":"version","in":"formData","type":"integer","required":true}`
	for _, params := range []string{
		id, version, id + "," + id, version + "," + version,
		strings.Replace(id, "integer", "string", 1) + "," + version,
		id + "," + strings.Replace(version, "true", "false", 1),
		id + "," + strings.Replace(version, "integer", "string", 1),
		id + "," + strings.Replace(version, "formData", "body", 1),
	} {
		raw := `{"paths":{"` + path + `":{"delete":{"parameters":[` + params + `],"responses":{"200":{}}}}}}`
		if _, err := clientSpec([]byte(raw)); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("未识别错误的删除参数 %s：%v", params, err)
		}
	}
}

func TestClientRejectsUnmappedParameters(t *testing.T) {
	const query = `{"in":"query","name":"page","type":"integer"}`
	const body = `{"in":"body","name":"body","schema":{"type":"object","properties":{"page":{"type":"integer"}}}}`
	for _, tc := range []struct {
		method, path, params string
	}{
		{"get", "/list", body},
		{"get", "/list", query + "," + strings.Replace(body, "integer", "string", 1)},
		{"get", "/list", query + "," + strings.Replace(body, `"properties"`, `"required":["page"],"properties"`, 1)},
		{"get", "/list", `{"in":"query","name":"ids","type":"array","items":{"type":"string"}},
			{"in":"body","name":"body","schema":{"type":"object","properties":{"ids":{"type":"array","items":{"type":"integer"}}}}}`},
		{"get", "/list", query + `,{"in":"body","name":"body","schema":{"$ref":"#/definitions/Page"}}`},
		{"post", "/v1/sys/audit/export", body + `,{"name":"new_filter","in":"formData","type":"string"}`},
	} {
		raw := `{"paths":{"` + tc.path + `":{"` + tc.method + `":{"consumes":["application/json"],"parameters":[` + tc.params + `],"responses":{"200":{}}}}}}`
		if _, err := clientSpec([]byte(raw)); err == nil || !strings.Contains(err.Error(), tc.path) {
			t.Errorf("%s %s 无法安全去重时应报告路径，实际 %v", tc.method, tc.path, err)
		}
	}
}

func TestClientKeepsRequiredQueryAfterBody(t *testing.T) {
	op := object{"parameters": []any{
		object{"name": "body", "in": "body", "schema": object{
			"type": "object", "required": []any{"id"}, "properties": object{"id": object{"type": "integer"}},
		}},
		object{"name": "id", "in": "query", "type": "integer", "required": true},
		object{"name": "page", "in": "query", "type": "integer"},
	}}
	if err := normalizeParameters("get", op); err != nil {
		t.Fatal(err)
	}
	got := op["parameters"].([]any)
	if len(got) != 2 || got[0].(object)["required"] != true || got[1].(object)["name"] != "page" {
		t.Fatalf("应保留全部查询参数及必填标记，实际 %v", got)
	}
}
