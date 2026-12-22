package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDifyDiagnosis(t *testing.T) {
	const form = `[{"select":{"variable":"city","options":["甲","乙"],"required":true}}]`
	fields := []Field{{Name: "city", Label: "city", Type: "select", Required: true, Options: []string{"甲", "乙"}}}
	for _, tc := range []struct {
		name, form   string
		fields       []Field
		schema, code string
	}{
		{"同步过的空表单", "[]", []Field{}, "current", ""},
		{"未同步", form, nil, "unsynced", ""},
		{"已同步", form, fields, "current", ""},
		{"字段删除", "[]", fields, "changed", ""},
		{"选项调整", `[{"select":{"variable":"city","options":["甲","丙"],"required":true}}]`, fields, "changed", ""},
		{"不支持文件", `[{"file":{"variable":"image"}}]`, fields, "unsupported", "schema"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/info":
					io.WriteString(w, `{"mode":"workflow","name":"应用"}`)
				case "GET /v1/parameters":
					fmt.Fprintf(w, `{"user_input_form":%s}`, tc.form)
				default:
					t.Error("诊断只能读取应用信息和表单")
				}
			})
			schema, err := c.Diagnose(t.Context(), App{Kind: "workflow"}, tc.fields)
			if schema != tc.schema || ErrorCode(err) != tc.code || calls.Load() != 2 {
				t.Fatalf("诊断 %q %q，访问次数 %d", schema, ErrorCode(err), calls.Load())
			}
		})
	}
}

func TestRagFlowDiagnosis(t *testing.T) {
	for _, tc := range []struct {
		name, kind, version, code string
		legacy                    bool
	}{
		{"新版助手", "chat", `{"version":"v1.1.0"}`, "", false},
		{"旧版检索", "retrieval", `"0.24.0"`, "", true},
		{"版本冲突", "chat", `"0.23.0"`, "protocol", false},
		{"未知版本", "chat", `"2.0.0"`, "protocol", false},
		{"权限不足", "chat", "", "auth", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := localClient(t, "ragflow", tc.legacy, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet {
					t.Error("不得创建会话或执行应用")
				}
				if r.URL.Path == "/api/v1/system/version" {
					if tc.version == "" {
						http.Error(w, "private", http.StatusForbidden)
						return
					}
					fmt.Fprintf(w, `{"code":0,"data":%s}`, tc.version)
					return
				}
				path := map[string]string{"chat": "chats", "retrieval": "datasets"}[tc.kind]
				if r.URL.Path != "/api/v1/"+path || r.URL.Query().Get("id") != "a" {
					t.Error("未检查指定资源")
				}
				io.WriteString(w, `{"code":0,"data":[{"id":"a"}]}`)
			})
			schema, err := c.Diagnose(t.Context(), App{tc.kind, "a"}, nil)
			if schema != "none" || ErrorCode(err) != tc.code || calls.Load() != 2 {
				t.Fatalf("诊断 %q %q，访问次数 %d", schema, ErrorCode(err), calls.Load())
			}
		})
	}
}

func TestSafeErrorCodes(t *testing.T) {
	for status, code := range map[int]string{400: "schema", 401: "auth", 403: "auth", 404: "not_found", 408: "deadline", 422: "schema", 429: "rate_limit", 500: "upstream", 504: "deadline"} {
		var calls atomic.Int32
		c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			http.Error(w, "private", status)
		})
		_, err := c.Run(t.Context(), App{Kind: "chat"}, Input{User: "user", Query: "问题"}, func(string) error { t.Error("错误内容不得透传"); return nil })
		if !errors.Is(err, ErrUpstream) || strings.Contains(err.Error(), "private") || calls.Load() != 1 || ErrorCode(fmt.Errorf("包装错误 %w", err)) != code {
			t.Errorf("上游 %d 分类错误或重放", status)
		}
	}
	c := localClient(t, "ragflow", false, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") == "gone" {
			io.WriteString(w, `{"code":0,"data":[]}`)
			return
		}
		io.WriteString(w, `{"code":429,"message":"private"}`)
	})
	for id, want := range map[string]string{"gone": "not_found", "a": "rate_limit"} {
		_, err := c.Diagnose(t.Context(), App{"chat", id}, nil)
		if ErrorCode(err) != want || strings.Contains(err.Error(), "private") {
			t.Error("资源诊断未保留安全错误码")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Diagnose(ctx, App{"chat", "a"}, nil); ErrorCode(err) != "cancelled" {
		t.Error("诊断请求取消未生效")
	}
	ctx, cancel = context.WithDeadline(t.Context(), time.Time{})
	defer cancel()
	if _, err := c.Diagnose(ctx, App{"chat", "a"}, nil); ErrorCode(err) != "deadline" {
		t.Error("诊断应遵守调用方更短的时限")
	}
}

func TestSafeStreamErrors(t *testing.T) {
	for _, tc := range []struct {
		platform    string
		app         App
		frame, code string
	}{
		{"ragflow", App{"chat", "a"}, `{"code":403,"message":"private"}`, "auth"},
		{"ragflow", App{"chat", "a"}, `{"code":0,"data":{"session_id":"other","answer":"private"}}`, "protocol"},
		{"dify", App{Kind: "chat"}, `{"event":"error","status":429,"message":"private"}`, "rate_limit"},
		{"dify", App{Kind: "chat"}, `{"event":"message","conversation_id":"other","answer":"private"}`, "protocol"},
	} {
		c := localClient(t, tc.platform, false, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "data: %s\n\n", tc.frame)
		})
		got, err := c.Run(t.Context(), tc.app, Input{User: "actor", Query: "问题", SessionId: "s"}, func(string) error {
			t.Error("错误帧或错误的会话不能产生预览")
			return nil
		})
		if ErrorCode(err) != tc.code || strings.Contains(err.Error(), "private") || got.SessionId != "s" || got.Answer != "" {
			t.Errorf("%s 流式错误分类或会话隔离失效", tc.platform)
		}
	}
}
