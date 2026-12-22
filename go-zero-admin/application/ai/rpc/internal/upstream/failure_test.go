package upstream

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIncompleteAndFailedStreams(t *testing.T) {
	const msg = "data: {\"event\":\"message\",\"answer\":\"半句\",\"conversation_id\":\"s\"}\n\n"
	for _, tt := range []struct {
		name, platform string
		app            App
		frames         string
		expected       error
	}{
		{"断流", "dify", App{Kind: "chat"}, msg, ErrIncomplete},
		{"终帧残缺", "dify", App{Kind: "chat"}, msg + `data: {"event":"message_end"}`, ErrIncomplete},
		{"会话更换", "dify", App{Kind: "chat"}, msg + `data: {"event":"message_end","conversation_id":"x"}` + "\n\n", ErrUpstream},
		{"上游错误", "dify", App{Kind: "chat"}, msg + `data: {"event":"error","message":"secret"}` + "\n\n", ErrUpstream},
		{"运行失败", "dify", App{Kind: "workflow"}, `data: {"event":"workflow_finished","data":{"status":"failed","total_tokens":7,"error":"secret"}}` + "\n\n", ErrUpstream},
		{"聊天流程中断", "dify", App{Kind: "chat"}, `data: {"event":"workflow_started"}` + "\n\n" + msg + `data: {"event":"message_end"}` + "\n\n", ErrIncomplete},
		{"超长帧", "dify", App{Kind: "chat"}, "data: " + strings.Repeat("A", maxFrame) + "\n\n", ErrIncomplete},
		{"超长回答", "dify", App{Kind: "chat"}, `data: {"event":"message","answer":"` + strings.Repeat("A", maxAnswer+1) + `"}` + "\n\n", ErrUpstream},
		{"超长终稿", "dify", App{Kind: "chat"}, msg + `data: {"event":"message_replace","answer":"` + strings.Repeat("A", maxAnswer+1) + `"}` + "\n\n", ErrUpstream},
		{"业务失败", "ragflow", App{"chat", "a"}, `data: {"code":500,"message":"secret","data":{"answer":"secret"}}` + "\n\n", ErrUpstream},
		{"回答内嵌错误", "ragflow", App{"chat", "a"}, `data: {"code":0,"data":{"session_id":"s","answer":"**ERROR**: secret","final":false}}` + "\n\n" + `data: {"code":0,"data":true}` + "\n\n", ErrUpstream},
		{"助手不匹配", "ragflow", App{"chat", "a"}, `data: {"code":0,"data":{"chat_id":"b","session_id":"s","answer":"secret"}}` + "\n\n", ErrUpstream},
		{"会话不匹配", "ragflow", App{"chat", "a"}, `data: {"code":0,"data":{"session_id":"s","answer":"半句"}}` + "\n\n" + `data: {"code":0,"data":{"session_id":"x","answer":"secret"}}` + "\n\n", ErrUpstream},
		{"无状态码", "ragflow", App{"chat", "a"}, `data: {"data":true}` + "\n\n", ErrUpstream},
		{"缺少终帧", "ragflow", App{"chat", "a"}, `data: {"code":0,"data":{"answer":"半句","session_id":"s","final":true}}` + "\n\n", ErrIncomplete},
		{"缺少检索结果", "ragflow", App{"retrieval", "a"}, `{"code":0,"data":{}}`, ErrUpstream},
		{"超长响应", "ragflow", App{"retrieval", "a"}, `{"code":0,"data":{"chunks":[]}}` + strings.Repeat(" ", maxFrame), ErrUpstream},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			c := localClient(t, tt.platform, false, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				io.WriteString(w, tt.frames)
			})
			result, err := c.Run(t.Context(), tt.app, Input{User: "actor", Query: "问题"}, func(text string) error {
				if text != "半句" {
					t.Error("泄露错误或输出超限")
				}
				return nil
			})
			if !errors.Is(err, tt.expected) || requests.Load() != 1 || result.Answer != "" {
				t.Fatalf("错误类别或调用次数不符，err=%v", err)
			}
			if tt.name == "运行失败" && (result.Tokens == nil || *result.Tokens != 7) {
				t.Fatal("失败后丢失已知用量")
			}
		})
	}
}

func TestRedirectAndStatusDoNotLeak(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusBadGateway} {
		var requests atomic.Int32
		c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.Header().Set("Location", "/sensitive")
			http.Error(w, "secret", status)
		})
		_, err := c.Run(t.Context(), App{Kind: "chat"}, Input{User: "actor", Query: "问题"}, func(string) error { t.Error("泄露响应"); return nil })
		if err != ErrUpstream || requests.Load() != 1 {
			t.Error("非成功请求不应重试、跟随重定向或泄露错误")
		}
	}
}

func TestUnconfirmedPostIsNeverRetried(t *testing.T) {
	var requests atomic.Int32
	c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		io.Copy(io.Discard, r.Body)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	})
	_, err := c.Run(t.Context(), App{Kind: "workflow"}, Input{User: "actor", Query: "问题"}, func(string) error { return nil })
	if err != ErrIncomplete || requests.Load() != 1 {
		t.Fatalf("已发送但未收到结果的请求必须标记为未知，且只发送一次，err=%v", err)
	}
}

func TestRagTruncatedPostIsUnknown(t *testing.T) {
	for _, app := range []App{{"chat", "a"}, {"retrieval", "a"}} {
		t.Run(app.Kind, func(t *testing.T) {
			var requests atomic.Int32
			c := localClient(t, "ragflow", true, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Length", "300")
				io.WriteString(w, `{"code":0,"data":{`)
			})
			_, err := c.Run(t.Context(), app, Input{User: "actor", Query: "问题"}, func(string) error {
				t.Error("响应不完整时不应输出")
				return nil
			})
			if err != ErrIncomplete || requests.Load() != 1 {
				t.Fatalf("POST 响应截断后不得重试或认定上游执行失败，err=%v", err)
			}
		})
	}
}

func TestStreamCancelClosesUpstream(t *testing.T) {
	for _, mode := range []string{"deadline", "cancel", "write"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			stopped := make(chan struct{})
			c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
				defer close(stopped)
				io.Copy(io.Discard, r.Body)
				io.WriteString(w, `data: {"event":"message","answer":"流","conversation_id":"s"}`+"\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
					t.Error("未释放上游请求")
				}
			})
			writeError := errors.New("写入失败")
			want := writeError
			if mode == "deadline" {
				var timeout context.CancelFunc
				ctx, timeout = context.WithTimeout(ctx, 400*time.Millisecond)
				defer timeout()
				want = context.DeadlineExceeded
			}
			if mode == "cancel" {
				want = context.Canceled
			}
			result, err := c.Run(ctx, App{Kind: "chat"}, Input{User: "actor", Query: "问题"}, func(string) error {
				switch mode {
				case "cancel":
					cancel()
				case "write":
					return writeError
				}
				return nil
			})
			if !errors.Is(err, want) || result.SessionId != "s" {
				t.Fatalf("结果或错误不符，err=%v", err)
			}
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Error("取消未传递给上游")
			}
		})
	}
}
