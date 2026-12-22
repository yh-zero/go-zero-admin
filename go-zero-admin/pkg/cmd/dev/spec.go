package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
)

type object = map[string]any

// 保留 goctl 原件；这里只补充统一协议出口和手写 handler 的实际传输约定。
func clientSpec(raw []byte) (object, error) {
	var doc object
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	paths, ok := doc["paths"].(object)
	if !ok || len(paths) == 0 {
		return nil, errors.New("缺少 Swagger paths")
	}
	delete(doc, "x-date")
	delete(doc, "schemes")
	doc["securityDefinitions"] = object{"Bearer": object{"type": "apiKey", "in": "header", "name": "Authorization", "description": "Bearer 加空格及当前身份的访问令牌，App 与后台分别登录"}}
	doc["security"] = []object{{"Bearer": []string{}}}
	for path, item := range paths {
		ops, ok := item.(object)
		if !ok {
			return nil, fmt.Errorf("无效路径 %s", path)
		}
		for method, value := range ops {
			op, _ := value.(object)
			responses, _ := op["responses"].(object)
			success, _ := responses["200"].(object)
			if success == nil {
				return nil, fmt.Errorf("%s %s 缺少成功响应", method, path)
			}
			if err := normalizeParameters(method, op); err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			// AiDeleteAppReq 通过 URL 传版本。租户删除等其他 DELETE 保留原请求体。
			if method == "delete" && (path == "/v1/sys/ai/apps/{id}" || path == "/v1/sys/ai/connections/{id}") {
				params, _ := op["parameters"].([]any)
				if len(params) != 2 {
					return nil, fmt.Errorf("DELETE %s: 应只包含 id 和 version 参数", path)
				}
				id, version := params[0].(object), params[1].(object)
				if id["name"] == "version" {
					id, version = version, id
				}
				if id["name"] != "id" || id["in"] != "path" || id["type"] != "integer" || id["required"] != true ||
					version["name"] != "version" || (version["in"] != "formData" && version["in"] != "query") ||
					version["type"] != "integer" || version["required"] != true {
					return nil, fmt.Errorf("DELETE %s: id 或 version 参数与契约不符", path)
				}
				version["in"] = "query"
				delete(op, "consumes")
			}
			delete(op, "schemes")
			switch path {
			case "/ping", "/ready", "/v1/sys/auth/captcha", "/v1/sys/auth/login", "/v1/sys/auth/refresh",
				"/v1/app/auth/options", "/v1/app/auth/register", "/v1/app/auth/login", "/v1/app/auth/refresh", "/v1/app/auth/email-code":
				op["security"] = []object{}
			default:
				if strings.HasPrefix(path, "/v1/sys/") {
					params, _ := op["parameters"].([]any)
					op["parameters"] = append(params, object{"in": "header", "name": "X-Dept-Id", "type": "integer", "format": "int64", "description": "当前账号获授权的部门 ID"})
				}
			}
			switch path {
			case "/v1/sys/ai/messages/stream":
				op["produces"] = []string{"text/event-stream", "application/json"}
				success["description"] = "SSE 事件 meta、delta、tool、done 或 error。仅 done 确认成功。开流前可能返回 JSON 业务错误。"
				success["schema"] = object{"type": "string"}
				continue
			case "/v1/sys/export/tasks/{id}/download", "/v1/sys/audit/export":
				op["produces"] = []string{"text/csv", "application/json"}
				success["description"] = "成功为 UTF-8 CSV 文件，业务失败为 JSON，请检查 Content-Type"
				success["schema"] = object{"type": "file"}
				continue
			case "/v1/sys/file/upload-multipart":
				op["consumes"] = []string{"multipart/form-data"}
				params, _ := op["parameters"].([]any)
				op["parameters"] = append(params, object{"name": "file", "in": "formData", "type": "file", "required": true, "description": "单个文件，1 字节至 10 MiB"})
			case "/ready":
				responses["503"] = object{"description": "依赖或数据库版本未就绪", "schema": envelope(nil)}
			}
			success["description"] = "按 code 判断业务结果，成功为 200，失败时可省略 result"
			success["schema"] = envelope(success["schema"])
		}
	}
	return doc, nil
}

// 同时带 json、form 标签的字段会被 goctl 重复描述。GET 只保留查询参数，
// JSON 请求（如审计导出）只保留请求体。先核对将移除的每个字段，避免静默丢参。
func normalizeParameters(method string, op object) error {
	if _, exists := op["parameters"]; !exists {
		return nil
	}
	params, ok := op["parameters"].([]any)
	if !ok {
		return errors.New("parameters 应为数组")
	}
	location := "query"
	if method != "get" {
		location = "formData"
	}
	var body object
	fields := make(object)
	for _, value := range params {
		param, _ := value.(object)
		name, _ := param["name"].(string)
		if name == "" {
			return errors.New("缺少参数名称")
		}
		switch param["in"] {
		case "body":
			if body != nil {
				return errors.New("重复请求体")
			}
			body = param
		case location:
			if fields[name] != nil {
				return fmt.Errorf("重复参数 %s", name)
			}
			fields[name] = param
		}
	}
	if body == nil || method != "get" && len(fields) == 0 {
		return nil
	}
	schema, _ := body["schema"].(object)
	properties, _ := schema["properties"].(object)
	if schema["type"] != "object" || len(properties) == 0 {
		return errors.New("无法核对请求体字段")
	}
	discard, removed := "body", properties
	if method != "get" {
		consumes, _ := op["consumes"].([]any)
		if len(consumes) != 1 || consumes[0] != "application/json" {
			return errors.New("无法合并请求体与表单参数")
		}
		discard, removed = "formData", fields
	}
	required, _ := schema["required"].([]any)
	for name := range removed {
		prop, _ := properties[name].(object)
		field, _ := fields[name].(object)
		kind, _ := prop["type"].(string)
		if kind == "" || field["type"] != kind || !reflect.DeepEqual(prop["format"], field["format"]) ||
			!reflect.DeepEqual(prop["items"], field["items"]) || slices.Contains(required, any(name)) != (field["required"] == true) {
			return fmt.Errorf("请求体与 %s 参数 %s 不一致", location, name)
		}
	}
	op["parameters"] = slices.DeleteFunc(params, func(value any) bool {
		return value.(object)["in"] == discard
	})
	return nil
}

func envelope(result any) object {
	fields := object{"code": object{"type": "integer"}, "msg": object{"type": "string"}}
	if result != nil {
		fields["result"] = result
	}
	return object{"type": "object", "properties": fields, "required": []string{"code", "msg"}}
}
func writeSpec() error {
	raw, err := os.ReadFile(swagger)
	if err != nil {
		return err
	}
	doc, err := clientSpec(raw)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	const out = "data/api/generated/client.json"
	if err = os.WriteFile(out, append(data, '\n'), 0644); err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}
