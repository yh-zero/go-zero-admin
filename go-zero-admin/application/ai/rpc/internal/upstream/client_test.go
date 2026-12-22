package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func localClient(t *testing.T, platform string, legacy bool, handler http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dummy" {
			t.Error("未使用预设连接的凭据")
		}
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	client, err := New(Config{Platform: platform, BaseURL: s.URL + "/", APIKey: "dummy", Legacy: legacy})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestConnectionValidation(t *testing.T) {
	for _, base := range []string{"", "file:///tmp", "http://", "https://user@example.test", "http://example.test/path?app=x", "http://example.test/#x"} {
		_, err := New(Config{Platform: "dify", BaseURL: base, APIKey: "dummy"})
		if !errors.Is(err, ErrConfig) {
			t.Errorf("允许了无效地址 %q", base)
		}
	}
	for _, a := range []App{{"chat", "../a"}, {"chat", "?x"}, {"chat", strings.Repeat("a", 129)}, {"workflow", "x"}, {"retrieval", ""}} {
		if a.Valid("ragflow") {
			t.Errorf("允许了错误的应用 %v", a)
		}
	}
	if (App{Kind: "retrieval"}).Valid("dify") || (App{Kind: "chat", ExternalId: "x"}).Valid("dify") {
		t.Fatal("允许了错误的 Dify 应用")
	}
}

func TestConnectionChecksUseMetadataOnly(t *testing.T) {
	for _, tt := range []struct {
		platform   string
		app        App
		path, body string
		ok         bool
	}{
		{"dify", App{Kind: "chat"}, "/v1/info", `{"mode":"advanced-chat"}`, true},
		{"dify", App{Kind: "workflow"}, "/v1/info", `{"mode":"workflow"}`, true},
		{"dify", App{Kind: "workflow"}, "/v1/info", `{"mode":"chat"}`, false},
		{"ragflow", App{"chat", "a"}, "/api/v1/chats", `{"code":0,"data":{"chats":[{"id":"a"}]}}`, true},
		{"ragflow", App{"chat", "a"}, "/api/v1/chats", `{"code":0,"data":[{"id":"a"}]}`, true},
		{"ragflow", App{"retrieval", "a"}, "/api/v1/datasets", `{"code":0,"data":[{"id":"a"}]}`, true},
		{"ragflow", App{"chat", "a"}, "/api/v1/chats", `{"code":0,"data":[{"id":"b"}]}`, false},
		{"ragflow", App{"retrieval", "a"}, "/api/v1/datasets", `{"code":102,"message":"private","data":[{"id":"a"}]}`, false},
	} {
		c := localClient(t, tt.platform, false, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != tt.path || r.URL.Query().Get("id") != tt.app.ExternalId {
				t.Error("应只读指定应用元信息")
			}
			io.WriteString(w, tt.body)
		})
		err := c.Test(t.Context(), tt.app)
		if (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrUpstream)) {
			t.Errorf("%s %s 返回 %v", tt.platform, tt.app.Kind, err)
		}
	}
}

func TestDifyChatStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	first := make(chan struct{})
	c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if r.Method != "POST" || r.URL.Path != "/v1/chat-messages" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			req["user"] != "opaque" || req["query"] != "问题" || req["conversation_id"] != "s" || req["response_mode"] != "streaming" {
			t.Error("对话请求参数错误")
		}
		io.WriteString(w, ": ping\r\n\r\ndata: {\"event\":\"workflow_started\"}\r\n\r\ndata: {\"event\":\"message\",\r\ndata: \"answer\":\"答\"}\r\n\r\n")
		w.(http.Flusher).Flush()
		select {
		case <-first:
		case <-ctx.Done():
			t.Error("首帧被缓冲")
			return
		}
		io.WriteString(w, `data: {"event":"message","answer":"案","conversation_id":"s"}

data: {"event":"message_end","metadata":{"usage":{"total_tokens":23},"retriever_resources":[{"document_name":"资料","content":"摘录"}]}}

data: {"event":"workflow_finished","data":{"status":"succeeded","outputs":{"text":"重复答案"}}}

`)
	})
	var text string
	result, err := c.Run(ctx, App{Kind: "chat"}, Input{User: "opaque", Query: "问题", SessionId: "s"}, func(s string) error {
		if text == "" {
			close(first)
		}
		text += s
		return nil
	})
	if err != nil || text != "答案" || result.SessionId != "s" || result.Tokens == nil || *result.Tokens != 23 ||
		len(result.Sources) != 1 || result.Sources[0] != (Source{"资料", "摘录"}) {
		t.Fatalf("回答、会话、引用或用量不符，err=%v", err)
	}
}

func TestDifyWorkflow(t *testing.T) {
	c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Inputs map[string]string }
		if r.URL.Path != "/v1/workflows/run" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Inputs["query"] != "文本" {
			t.Error("未按工作流参数发送")
		}
		io.WriteString(w, `data: {"event":"node_finished","data":{"outputs":{"text":"internal"}}}

data: {"event":"workflow_finished","data":{"status":"succeeded","outputs":{"result":"成品"},"total_tokens":0}}

`)
	})
	var text string
	result, err := c.Run(t.Context(), App{Kind: "workflow"}, Input{User: "actor", Query: "文本"}, func(s string) error { text += s; return nil })
	if err != nil || text != "成品" || result.Answer != text || result.Tokens == nil || *result.Tokens != 0 {
		t.Fatalf("工作流输出或零用量错误，err=%v", err)
	}
}

func TestAgentClosingSummaryAndRepeatedSources(t *testing.T) {
	c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `data: {"event":"agent_message","conversation_id":"first","answer":"答"}

data: {"event":"agent_message","answer":"案"}

data: {"event":"message","answer":"答案"}

data: {"event":"message_end","metadata":{"usage":{"total_tokens":-1},"retriever_resources":[{"document_name":"资料","content":"摘录"},{"document_name":"资料","content":"摘录"}]}}

`)
	})
	var answer string
	result, err := c.Run(t.Context(), App{Kind: "chat"}, Input{User: "actor", Query: "问题"}, func(s string) error {
		answer += s
		return nil
	})
	if err != nil || answer != "答案" || result.SessionId != "first" || result.Tokens != nil || len(result.Sources) != 1 {
		t.Fatalf("Agent 汇总帧或引用重复，err=%v", err)
	}
}

func TestRagSessionsAndCitations(t *testing.T) {
	for _, tt := range []struct {
		name            string
		legacy          bool
		session, frames string
		count           int32
	}{
		{"1.x", false, "", `data:{"code":0,"data":{"session_id":"s","start_to_think":true}}

data:{"code":0,"data":{"answer":"隐藏推理"}}

data:{"code":0,"data":{"end_to_think":true}}

data:{"code":0,"data":{"answer":"答"}}

data:{"code":0,"data":{"answer":"案"}}

`, 1},
		{"0.23", true, "", `data:{"code":0,"data":{"answer":"<think>隐藏"}}

data:{"code":0,"data":{"answer":"<think>隐藏</think>答"}}

data:{"code":0,"data":{"answer":"<think>隐藏</think>答案"}}

`, 2},
		{"0.24", true, "s", `data:{"code":0,"data":{"final":false,"answer":"答"}}

data:{"code":0,"data":{"final":false,"answer":"案"}}

`, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var count atomic.Int32
			c := localClient(t, "ragflow", tt.legacy, func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				var req map[string]any
				if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("请求非 JSON POST")
				}
				switch r.URL.Path {
				case "/api/v1/chats/a/sessions":
					if !tt.legacy || req["user_id"] != "actor" || req["question"] != nil {
						t.Error("预创建会话参数错误")
					}
					io.WriteString(w, `{"code":0,"data":{"id":"s"}}`)
					return
				case "/api/v1/chats/a/completions":
					if !tt.legacy || req["session_id"] != "s" {
						t.Error("旧协议未沿用会话")
					}
				case "/api/v1/chat/completions":
					if tt.legacy || req["chat_id"] != "a" || req["session_id"] != nil {
						t.Error("新协议应用参数错误")
					}
				default:
					t.Error("错误的上游路径")
				}
				if req["question"] != "问题" || req["stream"] != true {
					t.Error("缺少问题或未开启流")
				}
				io.WriteString(w, tt.frames+`data:{"code":0,"data":{"reference":{"chunks":[{"document_name":"来源","content":"原文"}]}}}

data:{"code":0,"data":true}

`)
			})
			var answer string
			result, err := c.Run(t.Context(), App{"chat", "a"}, Input{User: "actor", Query: "问题", SessionId: tt.session}, func(s string) error { answer += s; return nil })
			if err != nil || result.SessionId != "s" || result.Tokens != nil || len(result.Sources) != 1 ||
				result.Sources[0] != (Source{"来源", "原文"}) || answer != "答案" || count.Load() != tt.count {
				t.Fatalf("会话、回答、引用或请求次数错误，err=%v", err)
			}
		})
	}
}

func TestRagRetrieval(t *testing.T) {
	c := localClient(t, "ragflow", false, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DatasetIds []string `json:"dataset_ids"`
			Question   string
		}
		if r.URL.Path != "/api/v1/retrieval" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			len(req.DatasetIds) != 1 || req.DatasetIds[0] != "a" || req.Question != "规章" {
			t.Error("检索应只使用指定数据集")
		}
		io.WriteString(w, `{"code":0,"data":{"chunks":[{"document_keyword":"制度","content":"摘录","highlight":"<em>文本</em>"}]}}`)
	})
	var answer string
	result, err := c.Run(t.Context(), App{"retrieval", "a"}, Input{User: "actor", Query: "规章"}, func(s string) error { answer += s; return nil })
	if err != nil || answer != "制度\n摘录" || result.Answer != answer || result.Tokens != nil || len(result.Sources) != 1 || result.Sources[0].Title != "制度" {
		t.Fatalf("检索输出不符，err=%v", err)
	}
}

func TestRagFollowUpWithFinalReferences(t *testing.T) {
	c := localClient(t, "ragflow", false, func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if json.NewDecoder(r.Body).Decode(&req) != nil || req["chat_id"] != "a" || req["session_id"] != "s" ||
			req["question"] != "追问" || req["store_history_messages"] != nil {
			t.Error("续聊应沿用指定应用的上游会话和默认历史策略")
		}
		io.WriteString(w, `data: {"code":0,"data":{"chat_id":"a","session_id":"s","start_to_think":true,"answer":"<think>隐藏"}}

data: {"code":0,"data":{"end_to_think":true,"answer":"</think>甲"}}

data: {"code":0,"data":{"final":false,"answer":"乙"}}

data: {"code":0,"data":{"final":true,"answer":"甲[1]乙","usage":{"total_tokens":77},"reference":{"chunks":[{"document_name":"资料","content":"原文"}]}}}

data: {"code":0,"data":true}

`)
	})
	var stream string
	result, err := c.Run(t.Context(), App{"chat", "a"}, Input{User: "actor", Query: "追问", SessionId: "s"}, func(text string) error {
		stream += text
		return nil
	})
	if err != nil || stream != "甲乙" || result.Answer != "甲[1]乙" || result.SessionId != "s" ||
		result.Tokens == nil || *result.Tokens != 77 || len(result.Sources) != 1 || result.Sources[0] != (Source{"资料", "原文"}) {
		t.Fatalf("RAGFlow 续聊、引用或用量错误，err=%v", err)
	}
}

func TestChatFinalAnswer(t *testing.T) {
	for _, tt := range []struct {
		name, platform string
		legacy         bool
		events         []string
		stream, answer string
	}{
		{"Dify Agent 汇总补齐回答", "dify", false, []string{
			`{"event":"agent_message","answer":"答"}`,
			`{"event":"message","answer":"答案"}`,
			`{"event":"message_end"}`,
		}, "答案", "答案"},
		{"Dify 审核后替换", "dify", false, []string{
			`{"event":"message","answer":"草稿"}`,
			`{"event":"message_replace","answer":"替换"}`,
			`{"event":"message_end"}`,
		}, "草稿", "替换"},
		{"RAGFlow 1.1 末帧重复全文", "ragflow", false, []string{
			`{"code":0,"data":{"final":false,"answer":"答"}}`,
			`{"code":0,"data":{"final":false,"answer":"答"}}`,
			`{"code":0,"data":{"final":true,"answer":"答答"}}`,
		}, "答答", "答答"},
		{"RAGFlow 1.1 思考结束同帧输出后补全文", "ragflow", false, []string{
			`{"code":0,"data":{"start_to_think":true,"answer":"<think>隐藏"}}`,
			`{"code":0,"data":{"end_to_think":true,"answer":"</think>答"}}`,
			`{"code":0,"data":{"final":true,"answer":"答案"}}`,
		}, "答案", "答案"},
		{"RAGFlow 1.1 修订引用", "ragflow", false, []string{
			`{"code":0,"data":{"final":false,"answer":"甲。乙。"}}`,
			`{"code":0,"data":{"final":true,"answer":"甲[1]。乙。"}}`,
		}, "甲。乙。", "甲[1]。乙。"},
		{"RAGFlow 1.1 仅终稿", "ragflow", false, []string{
			`{"code":0,"data":{"final":true,"answer":"答案"}}`,
		}, "答案", "答案"},
		{"RAGFlow 0.24 空终稿", "ragflow", true, []string{
			`{"code":0,"data":{"final":false,"answer":"答"}}`,
			`{"code":0,"data":{"final":false,"answer":"案"}}`,
			`{"code":0,"data":{"final":true,"answer":""}}`,
		}, "答案", "答案"},
		{"RAGFlow 0.23 累计回答修订引用", "ragflow", true, []string{
			`{"code":0,"data":{"answer":"<think>隐藏</think>答"}}`,
			`{"code":0,"data":{"answer":"<think>隐藏</think>答案"}}`,
			`{"code":0,"data":{"answer":"<think>隐藏</think>答[1]案"}}`,
		}, "答案", "答[1]案"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := App{Kind: "chat"}
			if tt.platform == "ragflow" {
				app.ExternalId = "a"
			}
			c := localClient(t, tt.platform, tt.legacy, func(w http.ResponseWriter, r *http.Request) {
				for _, event := range tt.events {
					io.WriteString(w, "data: "+event+"\n\n")
				}
				if tt.platform == "ragflow" {
					io.WriteString(w, `data: {"code":0,"data":true}`+"\n\n")
				}
			})
			var stream string
			result, err := c.Run(t.Context(), app, Input{User: "actor", Query: "问题", SessionId: "s"}, func(text string) error {
				stream += text
				return nil
			})
			if err != nil || stream != tt.stream || result.Answer != tt.answer {
				t.Fatalf("增量或最终回答不符，err=%v", err)
			}
		})
	}
}
