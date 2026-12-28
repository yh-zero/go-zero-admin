package upstream

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRagAnswerErrorMarker(t *testing.T) {
	const (
		logLine      = "Log level **ERROR** means an operation failed."
		previewFrame = `{"answer":"预览"}`
	)
	for _, tc := range []struct {
		name            string
		legacy          bool
		frames          []string
		preview, answer string
		wantErr         error
	}{
		{"正文加粗", false, []string{`{"answer":"` + logLine + `"}`}, logLine, logLine, nil},
		{"行内引用", false, []string{`{"answer":"日志格式为 **ERROR**: 示例"}`}, "日志格式为 **ERROR**: 示例", "日志格式为 **ERROR**: 示例", nil},
		{"分帧加粗", false, []string{
			`{"answer":"Log level "}`, `{"answer":"**ER"}`, `{"answer":"ROR**"}`, `{"answer":" means an operation failed."}`,
		}, logLine, logLine, nil},
		{"仅加粗无冒号", false, []string{`{"answer":"**ERROR**"}`}, "**ERROR**", "**ERROR**", nil},
		{"思考及终稿含加粗", false, []string{
			`{"start_to_think":true,"answer":"<think>**ERROR**"}`,
			`{"end_to_think":true,"answer":"</think>正文"}`,
			`{"final":true,"answer":"<think>隐藏</think>` + logLine + `"}`,
		}, "正文", logLine, nil},
		{"终稿替换未决前缀", false, []string{`{"answer":"**ERR"}`, `{"answer":"正文","final":true}`}, "正文", "正文", nil},
		{"累计帧覆盖未决前缀", true, []string{`{"answer":"**ERR"}`, `{"answer":"**ERROR** 表示失败"}`}, "**ERROR** 表示失败", "**ERROR** 表示失败", nil},
		{"带空白的首行错误", false, []string{`{"answer":" \r\n\t**ERROR**: secret"}`}, "", "", ErrUpstream},
		{"中途错误帧", false, []string{previewFrame, `{"answer":"**ERROR**: secret","final":false}`}, "预览", "", ErrUpstream},
		{"换行后嵌入错误", false, []string{`{"answer":"预览\n**ERROR**: secret"}`}, "", "", ErrUpstream},
		{"分帧嵌入错误", false, []string{
			previewFrame, `{"answer":"**ER"}`, `{"answer":"ROR**"}`, `{"answer":": secret"}`,
		}, "预览", "", ErrUpstream},
		{"思考时分帧错误", false, []string{
			`{"start_to_think":true,"answer":"<think>**ERR"}`,
			`{"answer":"OR**: secret"}`,
			`{"end_to_think":true,"answer":"</think>正文"}`,
		}, "", "", ErrUpstream},
		{"思考未结束", false, []string{previewFrame, `{"start_to_think":true,"answer":"<think>**ERROR**"}`}, "预览", "", ErrIncomplete},
		{"终稿思考未闭合", false, []string{previewFrame, `{"final":true,"answer":"<think>隐藏"}`}, "预览", "", ErrIncomplete},
		{"累计帧思考未闭合", true, []string{previewFrame, `{"answer":"<think>隐藏"}`}, "预览", "", ErrIncomplete},
		{"累计帧思考后补齐", true, []string{
			previewFrame, `{"answer":"<think>隐藏"}`, `{"answer":"<think>隐藏</think>正文"}`,
		}, "预览", "正文", nil},
		{"思考结束同帧错误", false, []string{
			`{"start_to_think":true}`, `{"end_to_think":true,"answer":"</think>**ERROR**: secret"}`,
		}, "", "", ErrUpstream},
		{"终稿错误", false, []string{previewFrame, `{"answer":"<think>隐藏</think>**ERROR**: secret","final":true}`}, "预览", "", ErrUpstream},
		{"累计帧嵌入错误", true, []string{previewFrame, `{"answer":"预览\n**ERROR**: secret"}`}, "预览", "", ErrUpstream},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			c := localClient(t, "ragflow", tc.legacy, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				io.WriteString(w, `data: {"code":0,"data":{"usage":{"total_tokens":7}}}`+"\n\n")
				for _, frame := range tc.frames {
					fmt.Fprintf(w, "data: {\"code\":0,\"data\":%s}\n\n", frame)
				}
				io.WriteString(w, `data: {"code":0,"data":true}`+"\n\n")
			})
			var preview strings.Builder
			result, err := c.Run(t.Context(), App{"chat", "a"}, Input{User: "actor", Query: "问题", SessionId: "s"}, func(text string) error {
				preview.WriteString(text)
				return nil
			})
			if err != tc.wantErr || result.Answer != tc.answer || preview.String() != tc.preview {
				t.Fatal("错误分类、预览或终稿不符")
			}
			if requests.Load() != 1 || result.SessionId != "s" || result.Tokens == nil || *result.Tokens != 7 {
				t.Fatal("调用次数、会话或已知用量不符")
			}
		})
	}
}

func TestRagTerminalFrameDuringThinking(t *testing.T) {
	c := localClient(t, "ragflow", false, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `data: {"code":0,"data":{"start_to_think":true}}

data: {"code":0,"data":true}

data: {"code":0,"data":{"end_to_think":true,"answer":"不应接收"}}

data: {"code":0,"data":true}

`)
	})
	got, err := c.Run(t.Context(), App{"chat", "a"}, Input{User: "actor", Query: "问题", SessionId: "s"}, func(string) error {
		t.Error("不应输出终帧之后的内容")
		return nil
	})
	if err != ErrIncomplete || got.Answer != "" {
		t.Fatal("思考期间收到终帧应立即判定响应不完整")
	}
}

func TestRagErrorMarkerSplitPositions(t *testing.T) {
	const marker = "**ERROR**:"
	for i := 1; i < len(marker); i++ {
		safe, pending, err := splitRagDelta("", "正文\r\n"+marker[:i])
		if err != nil || safe != "正文\r\n" || pending != marker[:i] {
			t.Fatalf("断点 %d 未及时交付正文或提前输出错误标记", i)
		}
		safe, pending, err = splitRagDelta(pending, marker[i:]+" secret")
		if err != ErrUpstream || safe != "" || pending != "" {
			t.Fatalf("断点 %d 未屏蔽上游错误", i)
		}
	}
}

func TestRagReferenceSnapshots(t *testing.T) {
	const first = `"reference":{"chunks":[{"document_name":"旧稿"}]}`
	const reordered = `"reference":{"chunks":[{"document_name":"乙"},{"document_name":"乙"},{"document_keyword":"甲"}]}`
	for _, tc := range []struct {
		name, snapshot string
		legacy         bool
		want           []Source
	}{
		{"终稿重排并保留重复序号", reordered, false, []Source{{"乙", ""}, {"乙", ""}, {"甲", ""}}},
		{"旧版累计帧修订", reordered, true, []Source{{"乙", ""}, {"乙", ""}, {"甲", ""}}},
		{"空引用清除预览", `"reference":{"chunks":[]}`, false, nil},
		{"明确撤回", `"reference":null`, false, nil},
		{"未携带引用沿用最近快照", `"usage":{"total_tokens":1}`, false, []Source{{"旧稿", ""}}},
		{"空片段不移动后续索引", `"reference":{"chunks":[{},{"document_name":"乙"}]}`, false, []Source{{"参考资料", ""}, {"乙", ""}}},
		{"重复片段也受上限约束", `"reference":{"chunks":[` + strings.Repeat(`{"document_name":"甲"},`, 10) + `{"document_name":"乙"}]}`, false, slices.Repeat([]Source{{"甲", ""}}, 10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := localClient(t, "ragflow", tc.legacy, func(w http.ResponseWriter, r *http.Request) {
				final := `"final":true,`
				if tc.legacy {
					final = ""
				}
				fmt.Fprintf(w, `data: {"code":0,"data":{"answer":"预览",%s}}

data: {"code":0,"data":{%s"answer":"正文[2]",%s}}

data: {"code":0,"data":true}

`, first, final, tc.snapshot)
			})
			got, err := c.Run(t.Context(), App{"chat", "a"}, Input{User: "actor", Query: "问题", SessionId: "s"}, func(string) error { return nil })
			if err != nil || got.Answer != "正文[2]" || !slices.Equal(got.Sources, tc.want) {
				t.Fatal("终稿与引用快照不一致")
			}
		})
	}
}

func TestDifyFixedInputBudget(t *testing.T) {
	workflow := App{Kind: "workflow"}
	fields := []Field{
		{Name: "fixed", Type: "paragraph"},
		{Name: "query", Type: "select", Required: true, Options: []string{"工作流提问"}},
		{Name: "memo", Type: "text", Required: true},
		{Name: "count", Type: "number", Required: true},
		{Name: "city", Type: "select", Required: true, Options: []string{" ", "北京", "上海市", "广东省深圳市"}, MaxLength: 3},
		{Name: "note", Type: "paragraph"},
	}
	fixed := map[string]string{"fixed": strings.Repeat("文", maxInputRunes-4)}
	if RemainingInputRunes(fixed) != 4 || RemainingInputRunes(nil) != 16000 || RemainingInputRunes(map[string]string{"a": strings.Repeat("字", maxInputRunes+1)}) != 0 {
		t.Fatal("剩余字符数计算错误")
	}
	if err := ValidateConstants(workflow, fields, fixed); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConstants(App{Kind: "chat"}, fields, fixed); !errors.Is(err, ErrInputs) {
		t.Fatal("普通对话的 query 属于表单预算")
	}
	fixed["fixed"] += "字"
	if err := ValidateConstants(workflow, fields, fixed); !errors.Is(err, ErrInputs) {
		t.Fatal("固定项应为必填文本、数字和有效选项保留空间")
	}
	fields[1].Options = []string{"", "  "}
	if err := ValidateConstants(workflow, fields, nil); !errors.Is(err, ErrInputs) {
		t.Fatal("工作流 query 虽单独计数仍需能提交")
	}
}

func TestBlankAnswerNeverCompletes(t *testing.T) {
	for _, tc := range []struct {
		platform string
		app      App
		frames   string
	}{
		{"dify", App{Kind: "chat"}, `data: {"event":"message","answer":" \n　","conversation_id":"s"}

data: {"event":"message_end"}

`},
		{"dify", App{Kind: "workflow"}, `data: {"event":"workflow_finished","data":{"status":"succeeded","outputs":{"text":""}}}

`},
		{"dify", App{Kind: "workflow"}, `data: {"event":"workflow_finished","data":{"status":"succeeded","outputs":{"text":"","摘要":" \n　","附注":null}}}

`},
		{"ragflow", App{"chat", "a"}, `data: {"code":0,"data":{"session_id":"s","final":true,"answer":" \t "}}

data: {"code":0,"data":true}

`},
	} {
		c := localClient(t, tc.platform, false, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.frames) })
		result, err := c.Run(t.Context(), tc.app, Input{User: "actor", Query: "问题"}, func(string) error { return nil })
		if !errors.Is(err, ErrIncomplete) || result.Answer != "" {
			t.Errorf("%s 空白输出被确认为成功", tc.app.Kind)
		}
	}
}

func TestDifyStructuredWorkflowOutput(t *testing.T) {
	for _, output := range []string{`{"count":0}`, `{"approved":false}`, `{"text":"","摘要":"正文"}`, `{"result":{"items":[]}}`} {
		if workflowOutput(json.RawMessage(output)) != output {
			t.Error("有效的结构化输出应保留原始字段和值")
		}
	}
}

func TestRagSessionIsolation(t *testing.T) {
	for _, legacy := range []bool{true, false} {
		c := localClient(t, "ragflow", legacy, func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Question  string
				SessionID string `json:"session_id"`
				UserID    string `json:"user_id"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("请求体无效")
				return
			}
			if strings.HasSuffix(r.URL.Path, "/sessions") {
				if !legacy || body.UserID == "" {
					t.Error("旧版建会话须关联身份")
				}
				fmt.Fprintf(w, `{"code":0,"data":{"id":"s-%s"}}`, body.UserID)
				return
			}
			actor, follow := strings.CutSuffix(body.Question, "-follow")
			want := ""
			if legacy || follow {
				want = "s-" + actor
			}
			if body.SessionID != want {
				t.Error("会话未按发起方复用")
			}
			fmt.Fprintf(w, `data: {"code":0,"data":{"session_id":"s-%s","answer":"答"}}

data: {"code":0,"data":true}

`, actor)
		})
		sessions := map[string]string{}
		for _, q := range []string{"one", "two", "one-follow", "two-follow"} {
			actor, _ := strings.CutSuffix(q, "-follow")
			got, err := c.Run(t.Context(), App{"chat", "a"}, Input{User: actor, Query: q, SessionId: sessions[actor]}, func(string) error { return nil })
			if err != nil || got.SessionId != "s-"+actor {
				t.Fatal("连接复用时会话串用")
			}
			sessions[actor] = got.SessionId
		}
	}
}
