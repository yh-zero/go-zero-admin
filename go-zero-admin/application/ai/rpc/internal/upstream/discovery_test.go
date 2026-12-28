package upstream

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProbeOnlyReadsMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, platform, protocol, body string
		want                           error
	}{
		{"Dify", "dify", "dify", `{"name":"应用","mode":"chat"}`, nil},
		{"Dify 缺少名称", "dify", "dify", `{"mode":"workflow"}`, errProtocol},
		{"Dify 缺少模式", "dify", "dify", `{"name":"应用"}`, errProtocol},
		{"Dify 不支持的应用", "dify", "dify", `{"name":"应用","mode":"completion"}`, ErrUnsupported},
		{"自动协议空列表", "ragflow", "auto", `{"code":0,"data":[]}`, nil},
		{"旧版", "ragflow", "legacy", `{"code":0,"data":[{"id":"id"}]}`, nil},
		{"新版", "ragflow", "v1", `{"code":0,"data":[{"id":"id"}],"total":5}`, nil},
		{"缺少业务状态", "ragflow", "v1", `{"data":[]}`, errProtocol},
		{"无效列表", "ragflow", "auto", `{"code":0,"data":[{}]}`, errProtocol},
		{"业务拒绝", "ragflow", "auto", `{"code":403,"message":"private"}`, errAuth},
		{"HTTP 拒绝", "dify", "dify", "", errAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			base := localClient(t, tc.platform, false, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				path := "/v1/info"
				if tc.platform == "ragflow" {
					path = "/api/v1/datasets?page=1&page_size=1"
				}
				if r.Method != http.MethodGet || r.URL.RequestURI() != path {
					t.Error("连接测试只允许读取指定元数据")
				}
				if tc.body == "" {
					http.Error(w, "private", http.StatusUnauthorized)
					return
				}
				io.WriteString(w, tc.body)
			})
			c, err := NewDynamic(base.cfg, tc.protocol)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Probe(t.Context()); err != tc.want || calls.Load() != 1 {
				t.Fatal("连接测试未返回安全分类或请求次数异常")
			}
		})
	}
}

func TestDifyDiscoverAndRun(t *testing.T) {
	var calls atomic.Int32
	c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/info":
			io.WriteString(w, `{"name":"表单助手","mode":"workflow","description":"忽略"}`)
		case "GET /v1/parameters":
			io.WriteString(w, `{"user_input_form":[
				{"text-input":{"variable":"query","label":"问题","required":true,"max_length":2}},
				{"paragraph":{"variable":"note","required":false}},
				{"select":{"variable":"city","label":"城市","options":["北京","上海"],"required":true}},
				{"number":{"variable":"limit","default":0,"required":true}}
			]}`)
		case "POST /v1/workflows/run":
			var payload struct {
				Inputs map[string]any
				Query  string
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Inputs) != 4 ||
				payload.Inputs["query"] != "问题" || payload.Inputs["note"] != "多行\n内容" ||
				payload.Inputs["city"] != "上海" || payload.Inputs["limit"] != float64(0) || payload.Query != "" {
				t.Error("工作流表单映射错误")
			}
			io.WriteString(w, `data: {"event":"workflow_finished","data":{"status":"succeeded","outputs":{"text":"答案"}}}`+"\n\n")
		default:
			t.Error("意外上游请求")
		}
	})
	discovery, err := c.Discover(t.Context(), "", 1, 20)
	if err != nil || discovery.Protocol != "dify" || len(discovery.List) != 1 || discovery.HasMore || calls.Load() != 2 {
		t.Fatalf("应用发现失败，err=%v", err)
	}
	resource := discovery.List[0]
	fields := resource.Fields
	if resource.Id != "" || resource.Name != "表单助手" || resource.Kind != "workflow" || len(fields) != 4 ||
		fields[0].Type != "text" || fields[0].Label != "问题" || fields[0].MaxLength != 2 ||
		fields[1].Type != "paragraph" || fields[1].Label != "note" || !slices.Equal(fields[2].Options, []string{"北京", "上海"}) ||
		!fields[3].Required || fields[3].Default != "0" {
		t.Fatal("未保留应用类型、参数顺序或字段约束")
	}
	app := App{Kind: resource.Kind}
	input := Input{User: "actor", Query: "问题", Fields: fields, Inputs: map[string]string{"city": "上海", "note": "多行\n内容"}}
	if err := ValidateInputs(app, input); err != nil {
		t.Fatal(err)
	}
	result, err := c.Run(t.Context(), app, input, func(string) error { return nil })
	if err != nil || result.Answer != "答案" || calls.Load() != 3 {
		t.Fatalf("生成时只允许执行一次，不应再次请求元数据，err=%v", err)
	}
}

func TestDifyInputRules(t *testing.T) {
	workflow := App{Kind: "workflow"}
	fields := []Field{
		{Name: "query", Type: "number", Required: true},
		{Name: "city", Type: "select", Required: true, Options: []string{"北京", "上海"}},
		{Name: "memo", Type: "text", MaxLength: 2},
	}
	if err := ValidateConstants(workflow, fields, map[string]string{"memo": "说明"}); err != nil {
		t.Fatal("固定参数可以省略用户必填项")
	}
	for _, values := range []map[string]string{{"query": "3"}, {"memo": "说明书"}, {"city": "未知"}, {"unknown": "x"}} {
		if err := ValidateConstants(workflow, fields, values); err != ErrInputs {
			t.Fatal("不应接受非法固定参数")
		}
	}
	c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
		t.Error("参数不合法时不应请求上游")
	})
	for _, tc := range []struct {
		question string
		values   map[string]string
	}{
		{"12", nil},
		{"12", map[string]string{"city": "未知"}},
		{"12", map[string]string{"city": "上海", "query": "42"}},
		{"12", map[string]string{"city": "上海", "other": "xx"}},
		{"NaN", map[string]string{"city": "上海"}},
		{"1e999", map[string]string{"city": "上海"}},
		{"1.2.3", map[string]string{"city": "上海"}},
	} {
		in := Input{User: "actor", Query: tc.question, Fields: fields, Inputs: tc.values}
		if err := ValidateInputs(workflow, in); err != ErrInputs {
			t.Fatal("错误的表单未被拦截")
		}
		if _, err := c.Run(t.Context(), workflow, in, func(string) error { return nil }); err != ErrInputs {
			t.Fatalf("发送前校验结果不一致，err=%v", err)
		}
	}
	inputs, err := buildInputs(workflow, Input{Query: "12.3", Fields: fields, Inputs: map[string]string{"city": "上海"}}, false)
	if err != nil || inputs["query"] != json.Number("12.3") || len(inputs) != 2 {
		t.Fatal("数字类型的工作流 query 应使用 JSON 数字传递")
	}
	choice := []Field{{Name: "query", Type: "select", Options: []string{"甲"}}}
	if ValidateInputs(workflow, Input{Query: "乙", Fields: choice}) != ErrInputs ||
		ValidateInputs(workflow, Input{Query: "甲", Fields: choice}) != nil {
		t.Fatal("问题应受工作流 query 选项约束")
	}
	if ValidateInputs(App{"chat", "id"}, Input{Fields: fields}) != ErrInputs ||
		ValidateInputs(workflow, Input{Fields: make([]Field, maxFields+1)}) != ErrInputs ||
		ValidateInputs(workflow, Input{Fields: []Field{{Name: "a", Type: "text"}, {Name: "b", Type: "text"}},
			Inputs: map[string]string{"a": strings.Repeat("字", maxInputRunes), "b": "x"}}) != ErrInputs {
		t.Fatal("不应接收 RAGFlow 额外参数或超限表单")
	}
}

func TestDifyQueryMapping(t *testing.T) {
	for _, test := range []struct {
		kind   string
		fields []Field
		key    string
	}{
		{"workflow", nil, "query"},
		{"workflow", []Field{}, ""},
		{"workflow", []Field{{Name: "topic", Type: "text", Default: "主题"}}, "topic"},
		{"chat", []Field{{Name: "topic", Type: "text", Default: "主题"}}, "topic"},
	} {
		c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Inputs map[string]string
				Query  string
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Inputs == nil {
				t.Error("缺少 inputs 对象")
			}
			if test.key == "" && len(body.Inputs) != 0 || test.key != "" && (len(body.Inputs) != 1 || body.Inputs[test.key] == "") {
				t.Error("不应注入未声明的 query")
			}
			if test.kind == "chat" {
				if body.Query != "问题" {
					t.Error("聊天问题应在顶层传递")
				}
				io.WriteString(w, `data: {"event":"message","conversation_id":"s","answer":"答"}`+"\n\n"+`data: {"event":"message_end"}`+"\n\n")
			} else {
				io.WriteString(w, `data: {"event":"workflow_finished","data":{"status":"succeeded","outputs":{"text":"答"}}}`+"\n\n")
			}
		})
		if _, err := c.Run(t.Context(), App{Kind: test.kind}, Input{User: "actor", Query: "问题", Fields: test.fields}, func(string) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDifyDiscoverEmptyForm(t *testing.T) {
	c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info":
			io.WriteString(w, `{"mode":"workflow","name":"无参数工作流"}`)
		case "/v1/parameters":
			io.WriteString(w, `{"user_input_form":[]}`)
		default:
			t.Error("意外上游请求")
		}
	})
	d, err := c.Discover(t.Context(), "", 1, 20)
	if err != nil || len(d.List) != 1 || d.List[0].Fields == nil || len(d.List[0].Fields) != 0 {
		t.Fatal("已同步的空表单必须与旧版未同步的工作流区分")
	}
}

func TestDiscoverUnsupportedForm(t *testing.T) {
	for _, form := range []string{
		`[{"file":{"variable":"attachment"}}]`,
		`[{"checkbox":{"variable":"allow"}}]`,
		`[{"number":{"variable":"n","default":"bad"}}]`,
		`[{"text-input":{"variable":"same"}},{"paragraph":{"variable":"same"}}]`,
		`[{"select":{"variable":"choice","options":[]}}]`,
	} {
		c := localClient(t, "dify", false, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/info" {
				io.WriteString(w, `{"mode":"advanced-chat","name":"测试"}`)
				return
			}
			io.WriteString(w, `{"user_input_form":`+form+`}`)
		})
		if d, err := c.Discover(t.Context(), "", 1, 20); err != ErrUnsupported || len(d.List) > 0 {
			t.Fatal("不支持的表单应明确拒绝")
		}
	}
}

func TestRagFlowResourceDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name, protocol, kind, body, version, want string
		more                                      bool
	}{
		{"新版助手", "auto", "chat", `{"code":0,"data":{"chats":[{"id":"a","name":"助手"}],"total":2}}`, `{"code":0,"data":{"version":"v1.1.0"}}`, "v1", false},
		{"旧版助手", "auto", "chat", `{"code":0,"data":[{"id":"a"}]}`, `{"code":0,"data":"0.24.0"}`, "legacy", true},
		{"数据集", "auto", "retrieval", `{"code":0,"data":[{"id":"a"}],"total":3}`, `{"code":0,"data":{"version":"v1.1.0-3-git"}}`, "v1", true},
		{"未知版本", "auto", "chat", `{"code":0,"data":[{"id":"a"}]}`, `{"code":0,"data":{"version":"2.0.0"}}`, "auto", true},
		{"无权取版本", "auto", "retrieval", `{"code":0,"data":[{"id":"a"}],"total":2}`, "", "auto", false},
		{"指定新版", "v1", "chat", `{"code":0,"data":[{"id":"a"}]}`, "", "v1", true},
		{"指定旧版", "legacy", "retrieval", `{"code":0,"data":[],"total":1}`, "", "legacy", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			base := localClient(t, "ragflow", false, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" {
					t.Error("不应生成或创建会话")
				}
				if r.URL.Path == "/api/v1/system/version" {
					if tc.version == "" {
						http.Error(w, "private", http.StatusForbidden)
						return
					}
					io.WriteString(w, tc.version)
					return
				}
				path := map[string]string{"chat": "chats", "retrieval": "datasets"}[tc.kind]
				if r.URL.Path != "/api/v1/"+path || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("page_size") != "1" {
					t.Error("资源或分页请求不符")
				}
				io.WriteString(w, tc.body)
			})
			c, err := NewDynamic(base.cfg, tc.protocol)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Discover(t.Context(), tc.kind, 2, 1)
			if err != nil || got.Protocol != tc.want || got.HasMore != tc.more || got.List == nil {
				t.Fatalf("资源列表或版本错误，err=%v", err)
			}
			if tc.name != "指定旧版" && (len(got.List) != 1 || got.List[0].Id != "a" || got.List[0].Kind != tc.kind || got.List[0].Fields == nil) {
				t.Fatal("资源标识或类型不符")
			}
			wantCalls := int32(1)
			if tc.protocol == "auto" {
				wantCalls++
				_, err = c.Run(t.Context(), App{tc.kind, "a"}, Input{User: "actor", Query: "问题"}, func(string) error { return nil })
				if err != ErrConfig {
					t.Error("auto 必须由调用方确认协议后才能运行")
				}
			}
			if calls.Load() != wantCalls {
				t.Error("额外探测或重试")
			}
		})
	}
}

func TestRagFlowVersionTimeoutRetainsResources(t *testing.T) {
	t.Parallel()
	base := localClient(t, "ragflow", false, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/system/version" {
			<-r.Context().Done()
			return
		}
		io.WriteString(w, `{"code":0,"data":[{"id":"a"}]}`)
	})
	c, err := NewDynamic(base.cfg, "auto")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Discover(t.Context(), "chat", 1, 20)
	if err != nil || got.Protocol != "auto" || len(got.List) != 1 || got.List[0].Id != "a" {
		t.Fatalf("探测超时应保留列表并允许手动选择协议，err=%v", err)
	}
}

func TestDiscoverRejectsInvalidTarget(t *testing.T) {
	var calls atomic.Int32
	base := localClient(t, "ragflow", false, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/private", http.StatusTemporaryRedirect)
	})
	if _, err := NewDynamic(base.cfg, "dify"); err != ErrConfig {
		t.Fatal("不匹配的协议未拒绝")
	}
	for _, tc := range []struct {
		kind       string
		page, size int64
	}{{"workflow", 1, 10}, {"chat", 0, 10}, {"retrieval", 1, 101}} {
		if _, err := base.Discover(t.Context(), tc.kind, tc.page, tc.size); err != ErrConfig {
			t.Fatal("错误的分页或类型未拒绝")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := base.Discover(ctx, "chat", 1, 1); err != context.Canceled {
		t.Fatal("未传播取消")
	}
	if _, err := base.Discover(t.Context(), "chat", 1, 1); err != ErrUpstream || calls.Load() != 1 {
		t.Fatal("元信息请求不可跟随重定向")
	}
}
