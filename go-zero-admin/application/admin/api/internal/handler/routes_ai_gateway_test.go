package handler

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/router"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// TestAIGatewayEndToEnd 由 test-migrations.mjs --with-ai 注入临时库。
// 沿用登录中间件建立的身份上下文，实际接口权限和应用授权均由 ai-rpc 查库复核。
func TestAIGatewayEndToEnd(t *testing.T) {
	dsn := os.Getenv("GOZERO_AI_TEST_DSN")
	if dsn == "" {
		t.Skip("仅在隔离 MySQL 上执行")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("隔离库配置无效")
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil || cfg.Net != "tcp" || host != "127.0.0.1" || port == "3306" || port == "3307" || cfg.DBName != "gozero_admin" || !cfg.ParseTime {
		t.Fatal("需要独立的本地临时数据库")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal("无法打开隔离库")
	}
	t.Cleanup(func() { db.Close() })
	name := "gateway_" + uuid.NewString()[:12]
	role := seedAIGatewayRole(t, db, name)
	var generated atomic.Int32
	mock := httptest.NewServer(ragGatewayStub(t, &generated))
	t.Cleanup(mock.Close)
	// RPC 使用部署时区，隔离库仍按原时区运行，验证 DATETIME 游标可按原值回读。
	cfg.Loc, err = time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	client, metrics := startGatewayRPC(t, cfg.FormatDSN(), name, mock.URL)

	installRouteResponseHandlers(t)
	mux := router.NewRouter()
	for _, route := range registeredAIRoutes(t, &svc.ServiceContext{AiRpc: client, Validator: svc.NewValidator()}) {
		if err := mux.Handle(route.Method, route.Path, route.Handler); err != nil {
			t.Fatal(err)
		}
	}
	admin := newAIGatewayHTTP(t, mux, 1, 1)
	member := newAIGatewayHTTP(t, mux, 2, 2)
	const base = "/v1/sys/ai"
	var app types.AiSaveAppResp
	admin.json("POST", base+"/apps", fmt.Sprintf(`{"name":%q,"connection_name":%q,"kind":"chat","external_id":"assistant","enabled":true}`, name, name), xerr.SUCCESS, &app)
	if app.Id <= 0 {
		t.Fatal("创建应用未返回编号")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, query := range []string{"DELETE FROM ai_call WHERE app_id=?", "DELETE FROM ai_thread WHERE app_id=?", "DELETE FROM ai_app_role WHERE app_id=?", "DELETE FROM ai_app WHERE id=?"} {
			if _, err := db.ExecContext(ctx, query, app.Id); err != nil {
				t.Error("清理本轮应用或会话失败")
			}
		}
	})
	id := uuid.NewString()
	denied := fmt.Sprintf(`{"request_id":%q,"app_id":%d,"question":"首次"}`, id, app.Id)
	member.json("POST", aiStreamPath, denied, xerr.NOT_FOUND, nil)
	admin.json("PUT", fmt.Sprintf("%s/apps/%d/roles", base, app.Id), fmt.Sprintf(`{"version":1,"role_ids":[%d]}`, role), xerr.SUCCESS, nil)
	var diagnosis types.AiTestResp
	admin.json("POST", fmt.Sprintf("%s/apps/%d/test", base, app.Id), `{"diagnose":true}`, xerr.SUCCESS, &diagnosis)
	if !diagnosis.Enabled || !diagnosis.Granted || diagnosis.Connection != "ok" || diagnosis.Protocol != "v1" || generated.Load() != 0 {
		t.Fatal("未授权请求或只读诊断不应触发模型")
	}

	body := fmt.Sprintf(`{"request_id":%q,"app_id":%d,"app_version":2,"question":"首次"}`, id, app.Id)
	reader := member.stream(body, id)
	final := readRouteSSEEvent(t, reader, "done")
	payload, err := json.Marshal(final)
	var done types.AiMessageResp
	if err != nil || json.Unmarshal(payload, &done) != nil {
		t.Fatal("无法解析终帧")
	}
	m := done.Message
	if m.Status != "succeeded" || m.RequestId != id || m.ThreadId <= 0 || m.Answer != "定稿[1]" || m.Tokens == nil || *m.Tokens != 9 ||
		len(m.Sources) != 1 || m.Sources[0].Title != "最终来源" || m.Sources[0].Content != "最终摘录" || generated.Load() != 1 {
		t.Fatal("回答终稿、引用、用量或上游次数错误")
	}
	var lookup types.AiMessageResp
	member.json("GET", base+"/requests/"+id, "", xerr.SUCCESS, &lookup)
	if !reflect.DeepEqual(lookup, done) {
		t.Fatal("按号回读与终帧不一致")
	}
	admin.json("GET", base+"/requests/"+id, "", xerr.NOT_FOUND, nil)
	member.json("POST", aiStreamPath, body, 409, nil)

	interrupted := uuid.NewString()
	body = fmt.Sprintf(`{"request_id":%q,"app_id":%d,"app_version":2,"thread_id":%d,"question":"中断"}`, interrupted, app.Id, m.ThreadId)
	reader = member.stream(body, interrupted)
	readRouteSSEEvent(t, reader, "error")
	var unknown types.AiMessageResp
	member.json("GET", base+"/requests/"+interrupted, "", xerr.SUCCESS, &unknown)
	if unknown.Message.Status != "unknown" || unknown.Message.RequestId != interrupted || unknown.Message.Answer != "" || unknown.Message.Tokens != nil || len(unknown.Message.Sources) != 0 {
		t.Fatal("断流不得将预览记为成功或推断用量")
	}
	member.json("POST", aiStreamPath, body, 409, nil)
	var history types.AiThreadResp
	member.json("GET", fmt.Sprintf("%s/threads/%d", base, m.ThreadId), "", xerr.SUCCESS, &history)
	if history.Total != 2 || !reflect.DeepEqual(history.List, []types.AiMessage{m, unknown.Message}) {
		t.Fatal("历史未按原顺序保存终稿与断流状态")
	}
	var calls types.AiCallsResp
	member.json("GET", base+"/calls?days=7&request_id="+interrupted, "", xerr.SUCCESS, &calls)
	if calls.Total != 1 || len(calls.List) != 1 || calls.List[0].RequestId != interrupted || calls.List[0].ErrorCode != "incomplete" ||
		calls.Summary.UnknownTokens != 1 || generated.Load() != 2 {
		t.Fatal("按号筛选调用失败或重复执行了请求")
	}
	resp, err := member.server.Client().Get(metrics)
	if err != nil {
		t.Fatal("无法读取本轮 ai-rpc 指标")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatal("读取本轮 ai-rpc 指标失败")
	}
	text := string(data)
	for _, sample := range []string{
		`gozero_admin_ai_duration_ms_count{phase="first"} 2`,
		`gozero_admin_ai_duration_ms_count{phase="complete"} 2`,
		`gozero_admin_ai_calls_total{status="succeeded"} 1`,
		`gozero_admin_ai_calls_total{status="unknown"} 1`,
		"gozero_admin_ai_tokens_total 9", "gozero_admin_ai_inflight 0",
	} {
		if !strings.Contains(text, "\n"+sample+"\n") {
			t.Errorf("未找到预期指标 %s", sample)
		}
	}
	t.Run("ThreadCursors", func(t *testing.T) {
		checkThreadCursors(t, db, app.Id, admin, member)
	})
}

func seedAIGatewayRole(t *testing.T, db *sql.DB, name string) int64 {
	t.Helper()
	res, err := db.ExecContext(t.Context(), "INSERT INTO sys_role(name,code,status) VALUES(?,?,1)", name, name)
	if err != nil {
		t.Fatal("创建隔离角色失败")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.ExecContext(ctx, "DELETE FROM casbin_rule WHERE v0=? OR v1=?", name, name); err != nil {
			t.Error("清理隔离角色策略失败")
		}
		if _, err := db.ExecContext(ctx, "DELETE FROM sys_role WHERE code=?", name); err != nil {
			t.Error("清理隔离角色失败")
		}
	})
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal("读取角色编号失败")
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES
 ('g','user:2',?,'dept:2',''),('p',?,'dept:2','/v1/sys/ai/*','GET'),('p',?,'dept:2','/v1/sys/ai/messages/stream','POST')`, name, name, name)
	if err != nil {
		t.Fatal("绑定临时角色及接口权限失败")
	}
	return id
}

func ragGatewayStub(t *testing.T, generated *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/chats":
			if r.URL.Query().Get("id") != "assistant" {
				t.Error("未检查绑定的助手")
			}
			io.WriteString(w, `{"code":0,"data":{"chats":[{"id":"assistant"}]}}`)
		case "GET /api/v1/system/version":
			io.WriteString(w, `{"code":0,"data":{"version":"v1.1.0"}}`)
		case "POST /api/v1/chat/completions":
			generated.Add(1)
			var req struct {
				Question string
				Chat     string `json:"chat_id"`
				Session  string `json:"session_id"`
				Stream   bool
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || !req.Stream || req.Chat != "assistant" ||
				!((req.Question == "首次" && req.Session == "") || (req.Question == "中断" && req.Session == "session")) {
				t.Error("上游请求的助手或会话不一致")
				http.Error(w, "", 400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, `data: {"code":0,"data":{"session_id":"session","answer":"预览","reference":{"chunks":[{"document_name":"临时来源"}]}}}

`)
			if req.Question == "首次" {
				io.WriteString(w, `data: {"code":0,"data":{"final":true,"answer":"定稿[1]","reference":{"chunks":[{"document_name":"最终来源","content":"最终摘录"}]},"usage":{"total_tokens":9}}}

data: {"code":0,"data":true}

`)
			}
		default:
			t.Error("收到预期之外的上游请求")
			http.NotFound(w, r)
		}
	}
}

// 独立编译 ai-rpc 入口，跨服务仅依赖生成的 gRPC 客户端。连接串只通过子进程环境注入。
func startGatewayRPC(t *testing.T, dsn, name, base string) (aipb.AiServiceClient, string) {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "ai-rpc")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if err := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-p", "1", "-o", binary, "go-zero-admin/application/ai/rpc").Run(); err != nil {
		t.Fatal("编译临时 ai-rpc 失败")
	}
	reserve := func() net.Listener {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	listener, dev := reserve(), reserve()
	addr := listener.Addr().String()
	config := fmt.Sprintf(`{"Name":"ai-gateway-test","Mode":"test","ListenOn":%q,"Timeout":15000,
		"DevServer":{"Enabled":true,"Host":"127.0.0.1","Port":%d,"EnablePprof":false,"EnableMetrics":true},
		"Mysql":{"DataSource":"${GOZERO_AI_TEST_DSN}"},"Limits":{},
		"Connections":[{"Name":%q,"Platform":"ragflow","BaseUrl":%q,"ApiKey":"dummy"}]}`, addr, dev.Addr().(*net.TCPAddr).Port, name, base)
	file := filepath.Join(dir, "ai.json")
	if err := os.WriteFile(file, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binary, "-f", file)
	cmd.Dir = dir
	cmd.Env = []string{"GOZERO_AI_TEST_DSN=" + dsn}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dev.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal("启动临时 ai-rpc 失败")
	}
	t.Logf("临时 ai-rpc PID=%d，地址 %s，指标 %s，上游桩 %s", cmd.Process.Pid, addr, dev.Addr(), base)
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if cmd.ProcessState == nil {
			t.Error("未确认临时 ai-rpc 退出")
		}
	})
	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithNoProxy())
	if err != nil {
		t.Fatal("创建测试客户端失败")
	}
	t.Cleanup(func() { conn.Close() })
	client := aipb.NewAiServiceClient(conn)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	options, err := client.GetOptions(ctx, &aipb.Actor{UserId: 1, DeptId: 1}, grpc.WaitForReady(true))
	if err != nil || len(options.Connections) != 1 || options.Connections[0].Name != name {
		t.Fatal("临时 ai-rpc 未就绪或未加载指定测试连接")
	}
	return client, "http://" + dev.Addr().String() + "/metrics"
}

type gatewayHTTP struct {
	t      *testing.T
	server *httptest.Server
}

func newAIGatewayHTTP(t *testing.T, mux http.Handler, user, dept int64) gatewayHTTP {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), middleware.CtxKeyUserID, user)
		ctx = context.WithValue(ctx, middleware.CtxKeyDeptId, dept)
		mux.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(server.Close)
	server.Client().Timeout = 15 * time.Second
	return gatewayHTTP{t, server}
}

func (s gatewayHTTP) request(method, path, body string) *http.Response {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.server.URL+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.server.Client().Do(req)
	if err != nil {
		s.t.Fatal("HTTP 请求失败")
	}
	s.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		s.t.Fatalf("HTTP 状态异常 %d", resp.StatusCode)
	}
	return resp
}

func (s gatewayHTTP) json(method, path, body string, want uint32, dest any) {
	s.t.Helper()
	resp := s.request(method, path, body)
	defer resp.Body.Close()
	var envelope struct {
		Code   uint32
		Result json.RawMessage
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") || json.NewDecoder(resp.Body).Decode(&envelope) != nil || envelope.Code != want {
		s.t.Fatalf("%s %s 业务码 %d，期望 %d", method, path, envelope.Code, want)
	}
	if dest != nil && json.Unmarshal(envelope.Result, dest) != nil {
		s.t.Fatal("JSON 响应结构错误")
	}
}

func (s gatewayHTTP) stream(body, id string) *bufio.Reader {
	s.t.Helper()
	resp := s.request("POST", aiStreamPath, body)
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		s.t.Fatal("请求未成功开流")
	}
	reader := bufio.NewReader(resp.Body)
	if readRouteSSEEvent(s.t, reader, "meta")["request_id"] != id || readRouteSSEEvent(s.t, reader, "delta")["text"] != "预览" {
		s.t.Fatal("请求号或预览错误")
	}
	return reader
}
