package aiservicelogic

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/grpc"
)

type capture struct {
	grpc.ServerStream
	frames []*aipb.StreamChunk
}

func (s *capture) Send(c *aipb.StreamChunk) error { s.frames = append(s.frames, c); return nil }

type cancelOnMeta struct {
	grpc.ServerStream
	cancel context.CancelFunc
}

func (s *cancelOnMeta) Send(*aipb.StreamChunk) error {
	s.cancel()
	return nil
}

func requireCode(t *testing.T, err error, code uint32) {
	t.Helper()
	ce, ok := xerr.AsCodeError(err)
	if !ok || ce.GetErrCode() != code {
		t.Fatalf("期望业务码 %d，实际 %v", code, err)
	}
}

func gatewayDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("GOZERO_AI_TEST_DSN")
	if dsn == "" {
		t.Skip("仅在独立 MySQL 上执行")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("隔离库配置无效")
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil || host != "127.0.0.1" || port == "3306" || port == "3307" || cfg.DBName != "gozero_admin" || !cfg.ParseTime {
		t.Fatal("需要独立的本地临时数据库")
	}
	sqlx.DisableLog()
	return dsn
}

func TestGateway(t *testing.T) {
	dsn := gatewayDSN(t)
	ctx := t.Context()
	conn := sqlx.NewMysql(dsn)
	var hits atomic.Int32
	var legacyUser atomic.Value
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/info" {
			fmt.Fprint(w, `{"mode":"chat","name":"测试助手"}`)
			return
		}
		if r.URL.Path == "/v1/parameters" {
			fmt.Fprint(w, `{"user_input_form":[]}`)
			return
		}
		if r.URL.Path != "/v1/chat-messages" {
			http.Error(w, "bad path", 404)
			return
		}
		var input struct {
			Query        string
			User         string
			Conversation string `json:"conversation_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if input.Query == "提问" {
			legacyUser.Store(input.User)
		}
		if input.Query == "追问" && (input.Conversation != "remote-session" || input.User != legacyUser.Load()) {
			t.Error("没有复用会话")
		}
		fmt.Fprint(w, "data: "+`{"event":"message","answer":"答复","conversation_id":"remote-session"}`+"\n\n")
		if input.Query == "修订" {
			fmt.Fprint(w, "data: "+`{"event":"message_replace","answer":"最终答复"}`+"\n\n")
		}
		if input.Query != "中断" {
			fmt.Fprint(w, "data: "+`{"event":"message_end","metadata":{"usage":{"total_tokens":15},"retriever_resources":[{"document_name":"指南","content":"资料"}]}}`+"\n\n")
		}
	}))
	defer mock.Close()
	var c config.Config
	c.Mysql.DataSource = dsn
	c.Connections = []config.Connection{{Name: "local", Platform: "dify", BaseUrl: mock.URL, ApiKey: uuid.NewString()}}
	s := svc.NewServiceContext(c)
	admin := &aipb.Actor{UserId: 1, DeptId: 1}
	other := &aipb.Actor{UserId: 2, DeptId: 2}
	save := NewSaveAppLogic(ctx, s)
	req := &aipb.SaveAppRequest{Actor: other, Name: "测试助手", Kind: "chat", ConnectionName: "local", Enabled: true}
	_, err := save.SaveApp(req)
	requireCode(t, err, 403)
	req.Actor = admin
	app, err := save.SaveApp(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, query := range []string{"DELETE FROM ai_call WHERE app_id=?", "DELETE FROM ai_thread WHERE app_id=?", "DELETE FROM ai_app_role WHERE app_id=?", "DELETE FROM ai_app WHERE id=?"} {
			if _, err := conn.ExecCtx(ctx, query, app.Id); err != nil {
				t.Error(err)
			}
		}
	}()
	if _, err := NewTestAppLogic(ctx, s).TestApp(&aipb.AppRequest{Actor: admin, Id: app.Id}); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 0 {
		t.Fatal("测试连接不能执行模型")
	}
	role := "test_ai_" + uuid.NewString()[:12]
	res, err := conn.ExecCtx(ctx, "INSERT INTO sys_role(name,code,status) VALUES (?,?,1)", role, role)
	if err != nil {
		t.Fatal(err)
	}
	roleId, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE v0=? OR v1=?", role, role); err != nil {
			t.Error(err)
		}
		if _, err := conn.ExecCtx(ctx, "DELETE FROM sys_role WHERE id=? AND code=?", roleId, role); err != nil {
			t.Error(err)
		}
	}()
	_, err = conn.ExecCtx(ctx, `INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES
 ('g','user:2',?,'dept:2',''),('p',?,'dept:2','/v1/sys/ai/workspace','GET'),
 ('p',?,'dept:2','/v1/sys/ai/threads/:id','GET'),('p',?,'dept:2','/v1/sys/ai/calls','GET'),
 ('p',?,'dept:2','/v1/sys/ai/messages/stream','POST')`, role, role, role, role, role)
	if err != nil {
		t.Fatal(err)
	}
	checkAccess := func(want bool) {
		t.Helper()
		ws, err := NewGetWorkspaceLogic(ctx, s).GetWorkspace(other)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, a := range ws.List {
			if a.Id == app.Id {
				found = true
				if a.ConnectionName != "" {
					t.Fatal("工作台泄露配置")
				}
			}
		}
		if found != want {
			t.Fatalf("应用可见性应为 %t", want)
		}
		diag, err := NewTestAppLogic(ctx, s).TestApp(&aipb.AppRequest{Actor: admin, Id: app.Id, Diagnose: true, UserId: other.UserId, DeptId: &other.DeptId})
		if err != nil || !diag.MemberChecked || diag.Visible != want || !diag.Workspace || diag.Connection != "ok" || diag.Schema != "unsynced" || diag.Granted != want {
			t.Fatalf("诊断与工作台授权不一致 %v", err)
		}
	}
	checkAccess(false)
	testApp := NewTestAppLogic(ctx, s)
	_, err = testApp.TestApp(&aipb.AppRequest{Actor: admin, Id: app.Id, Diagnose: true, UserId: 2})
	requireCode(t, err, 400)
	diag, err := testApp.TestApp(&aipb.AppRequest{Actor: admin, Id: app.Id, Diagnose: true, UserId: 1, DeptId: &admin.DeptId})
	if err != nil || !diag.Menu || !diag.Stream || !diag.Visible || diag.Granted || hits.Load() != 0 {
		t.Fatalf("全局管理员预检失败或调用了模型 %v", err)
	}
	var noDept int64
	diag, err = testApp.TestApp(&aipb.AppRequest{Actor: admin, Id: app.Id, Diagnose: true, UserId: admin.UserId, DeptId: &noDept})
	if err != nil || !diag.MemberChecked || diag.Workspace || diag.Menu || diag.Stream || diag.Visible {
		t.Fatalf("显式无部门预检不能绕过主部门 %v", err)
	}
	grant := NewGrantRolesLogic(ctx, s)
	// 即使部门角色被授予全部 AI 接口，也不能修改全局配置或给自己授权。
	if _, err := conn.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('p',?,'dept:2','/v1/sys/ai/*','*')", role); err != nil {
		t.Fatal(err)
	}
	if _, err := NewListAppsLogic(ctx, s).ListApps(&aipb.AppsRequest{Actor: other}); err != nil {
		t.Fatalf("部门只读权限无效 %v", err)
	}
	_, err = NewListConnectionsLogic(ctx, s).ListConnections(other)
	requireCode(t, err, 403)
	_, err = NewSaveConnectionLogic(ctx, s).SaveConnection(&aipb.SaveConnectionRequest{Actor: other})
	requireCode(t, err, 403)
	_, err = NewDeleteConnectionLogic(ctx, s).DeleteConnection(&aipb.AppRequest{Actor: other, Id: 1, Version: 1})
	requireCode(t, err, 403)
	_, err = NewListResourcesLogic(ctx, s).ListResources(&aipb.ResourcesRequest{Actor: other, ConnectionName: "local"})
	requireCode(t, err, 403)
	_, err = grant.GrantRoles(&aipb.GrantRequest{Actor: other, Id: app.Id, Version: 1, RoleIds: []int64{roleId}})
	requireCode(t, err, 403)
	_, err = NewDeleteAppLogic(ctx, s).DeleteApp(&aipb.AppRequest{Actor: other, Id: app.Id, Version: 1})
	requireCode(t, err, 403)
	_, err = NewTestAppLogic(ctx, s).TestApp(&aipb.AppRequest{Actor: other, Id: app.Id})
	requireCode(t, err, 403)
	req.Actor = other
	_, err = save.SaveApp(req)
	requireCode(t, err, 403)
	req.Actor = admin
	g := &aipb.GrantRequest{Actor: admin, Id: app.Id, Version: 1, RoleIds: []int64{roleId}}
	if _, err := grant.GrantRoles(g); err != nil {
		t.Fatal(err)
	}
	checkAccess(true)
	_, err = testApp.TestApp(&aipb.AppRequest{Actor: other, Id: app.Id, Diagnose: true, UserId: 1, DeptId: &admin.DeptId})
	requireCode(t, err, 403)
	// 附加部门由另一角色提供资格，当前用户仍继承全局绑定的应用授权。
	member := role + "_member"
	if _, err := conn.ExecCtx(ctx, "INSERT INTO sys_role(name,code,status) VALUES(?,?,1)", member, member); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.ExecCtx(ctx, "DELETE FROM casbin_rule WHERE ptype='g' AND v0='user:2' AND v1=? AND v2='dept:3'", member); err != nil {
			t.Error(err)
		}
		if _, err := conn.ExecCtx(ctx, "DELETE FROM sys_role WHERE code=?", member); err != nil {
			t.Error(err)
		}
	}()
	if _, err := conn.ExecCtx(ctx, "INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('g','user:2',?,'*',''),('p',?,'*','/v1/sys/*','GET'),('g','user:2',?,'dept:3','')", role, role, member); err != nil {
		t.Fatal(err)
	}
	other.DeptId = 3
	checkAccess(true)
	other.DeptId = 2
	_, err = NewGetWorkspaceLogic(ctx, s).GetWorkspace(&aipb.Actor{UserId: 2, DeptId: 0})
	requireCode(t, err, 403)
	_, err = grant.GrantRoles(g)
	requireCode(t, err, 409)
	g.Version = 2
	g.RoleIds = []int64{roleId, 1 << 50}
	_, err = grant.GrantRoles(g)
	requireCode(t, err, 400)
	checkAccess(true)
	apps, err := NewListAppsLogic(ctx, s).ListApps(&aipb.AppsRequest{Actor: admin, Keyword: "测试助手", Platform: "dify", Enabled: "true"})
	if err != nil || len(apps.List) == 0 || apps.List[0].Version != 2 || len(apps.List[0].RoleIds) != 1 {
		t.Fatalf("应用与授权列表异常 %v", err)
	}
	send := NewSendMessageStreamLogic(ctx, s)
	msg := &aipb.SendMessageRequest{Actor: admin, RequestId: uuid.NewString(), AppId: app.Id, Question: "提问"}
	stream := new(capture)
	if err := send.SendMessageStream(msg, stream); err != nil {
		t.Fatal(err)
	}
	if len(stream.frames) != 3 || stream.frames[0].Type != "meta" || stream.frames[1].Text != "答复" || stream.frames[2].Type != "done" {
		t.Fatal("流帧序列错误")
	}
	done := stream.frames[2].Message
	if done.Status != "succeeded" || done.GetTokens() != 15 || len(done.Sources) != 1 || done.Sources[0].Title != "指南" {
		t.Fatal("用量或来源错误")
	}
	requireCode(t, send.SendMessageStream(msg, new(capture)), 409)
	if hits.Load() != 1 {
		t.Fatal("重复调用上游")
	}
	thread := &aipb.ThreadRequest{Actor: other, Id: done.ThreadId}
	_, err = NewGetThreadLogic(ctx, s).GetThread(thread)
	requireCode(t, err, 404)
	msg.ThreadId = done.ThreadId
	msg.RequestId = uuid.NewString()
	msg.Actor = other
	requireCode(t, send.SendMessageStream(msg, new(capture)), 404)
	msg.Actor = admin
	msg.Question = "追问"
	// 旧平台启用实例标识后，之前的会话仍须使用创建时的上游身份。
	c.InstanceId = uuid.NewString()
	send = NewSendMessageStreamLogic(ctx, svc.NewServiceContext(c))
	if err := send.SendMessageStream(msg, new(capture)); err != nil {
		t.Fatal(err)
	}
	msg.RequestId = uuid.NewString()
	msg.Question = "中断"
	stream = new(capture)
	if err := send.SendMessageStream(msg, stream); err != nil || stream.frames[len(stream.frames)-1].Type != "error" {
		t.Fatalf("断流必须失败 %v", err)
	}
	lookup := NewGetRequestLogic(ctx, s)
	saved, err := lookup.GetRequest(&aipb.LookupRequest{Actor: admin, RequestId: msg.RequestId})
	if err != nil || saved.Status != "unknown" || saved.Tokens != nil || saved.Answer != "" {
		t.Fatalf("断流记录异常 %v", err)
	}
	_, err = lookup.GetRequest(&aipb.LookupRequest{Actor: &aipb.Actor{UserId: 1, DeptId: 2}, RequestId: msg.RequestId})
	requireCode(t, err, 404)
	thread.Actor = admin
	history, err := NewGetThreadLogic(ctx, s).GetThread(thread)
	if err != nil || history.Total != 3 || history.List[0].RequestId != done.RequestId {
		t.Fatalf("历史消息异常 %v", err)
	}
	threads, err := NewListThreadsLogic(ctx, s).ListThreads(&aipb.ThreadsRequest{Actor: admin, Keyword: "提问"})
	if err != nil || len(threads.List) != 1 {
		t.Fatalf("会话数量异常 %v", err)
	}
	threads, err = NewListThreadsLogic(ctx, s).ListThreads(&aipb.ThreadsRequest{Actor: admin, Keyword: "提问", Page: 2, PageSize: 1})
	if err != nil || threads.Total != 1 || len(threads.List) != 0 {
		t.Fatalf("空页应保留会话总数 %v", err)
	}
	calls := NewListCallsLogic(ctx, s)
	filter := &aipb.CallsRequest{Actor: admin, Days: 7, AppId: app.Id}
	stats, err := calls.ListCalls(filter)
	if err != nil || stats.Total != 3 || stats.Succeeded != 2 || stats.Tokens != 30 || stats.UnknownTokens != 1 {
		t.Fatalf("汇总异常 %v", err)
	}
	filter.Actor = other
	exact := &aipb.CallsRequest{Actor: admin, Days: 7, RequestId: done.RequestId}
	found, err := calls.ListCalls(exact)
	if err != nil || found.Total != 1 || len(found.List) != 1 || found.List[0].RequestId != done.RequestId {
		t.Fatalf("精确查找请求失败 %v", err)
	}
	exact.Actor = other
	found, err = calls.ListCalls(exact)
	if err != nil || found.Total != 0 || len(found.List) != 0 {
		t.Fatalf("按号查询越过部门边界 %v", err)
	}
	exact.RequestId = "bad"
	_, err = calls.ListCalls(exact)
	requireCode(t, err, 400)
	stats, err = calls.ListCalls(filter)
	if err != nil || stats.Total != 0 {
		t.Fatalf("跨部门记录泄露 %v", err)
	}
	filter.DeptId = 1
	_, err = calls.ListCalls(filter)
	requireCode(t, err, 403)
	// 上游审核后修订回答，终帧和按原请求号查询都只能返回修订稿。
	revision := &aipb.SendMessageRequest{Actor: other, RequestId: uuid.NewString(), AppId: app.Id, Question: "修订"}
	revised := new(capture)
	if err := send.SendMessageStream(revision, revised); err != nil {
		t.Fatal(err)
	}
	saved, err = lookup.GetRequest(&aipb.LookupRequest{Actor: other, RequestId: revision.RequestId})
	if err != nil || saved.Answer != "最终答复" || len(revised.frames) != 3 || revised.frames[2].GetMessage().GetAnswer() != saved.Answer {
		t.Fatalf("终帧或持久化回答未使用修订稿 %v", err)
	}
	sc := model.Scope{Admin: true, UserId: 1, DeptId: 1}
	pending := reserveOnce(t, ctx, s.Store, sc, app.Id, done.ThreadId)
	if _, err := conn.ExecCtx(ctx, "UPDATE ai_call SET created_at=NOW()-INTERVAL 5 MINUTE WHERE id=?", pending.Call.Id); err != nil {
		t.Fatal(err)
	}
	pending.Call.Status = "succeeded"
	if err := s.Store.Finish(ctx, pending.Call, "late"); err != model.ErrConflict {
		t.Fatal("迟到回执不应成功")
	}
	saved, err = lookup.GetRequest(&aipb.LookupRequest{Actor: admin, RequestId: pending.Call.RequestId})
	if err != nil || saved.Status != "unknown" {
		t.Fatalf("超时保护异常 %v", err)
	}
	// 正文和调用明细可以独立过期。仍保留的请求号只用于防重。
	if _, err := conn.ExecCtx(ctx, "UPDATE ai_call SET thread_id=0,question='',answer='',sources='' WHERE id=?", done.Id); err != nil {
		t.Fatal(err)
	}
	_, err = lookup.GetRequest(&aipb.LookupRequest{Actor: admin, RequestId: done.RequestId})
	requireCode(t, err, 404)
	if _, err := conn.ExecCtx(ctx, "UPDATE ai_call SET app_name='' WHERE id=?", pending.Call.Id); err != nil {
		t.Fatal(err)
	}
	found, err = calls.ListCalls(&aipb.CallsRequest{Actor: admin, Days: 7, RequestId: pending.Call.RequestId})
	if err != nil || found.Total != 0 || len(found.List) != 0 {
		t.Fatal("已过期的明细仍可查询")
	}
	if _, err = lookup.GetRequest(&aipb.LookupRequest{Actor: admin, RequestId: pending.Call.RequestId}); err != nil {
		t.Fatal("未过期的正文应可回读")
	}
	if host := os.Getenv("GOZERO_AI_TEST_REDIS"); host != "" {
		ip, port, err := net.SplitHostPort(host)
		if err != nil || ip != "127.0.0.1" || port == "6379" {
			t.Fatal("需要独立临时 Redis")
		}
		c.Limits = config.Limits{RedisHost: host, UserConcurrent: 1, UserDaily: 1}
		limited := NewSendMessageStreamLogic(ctx, svc.NewServiceContext(c))
		request := &aipb.SendMessageRequest{Actor: admin, RequestId: done.RequestId, AppId: app.Id, Question: "额度检查"}
		before := hits.Load()
		requireCode(t, limited.SendMessageStream(request, new(capture)), 409)
		cancelCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		request.RequestId = uuid.NewString()
		if err := NewSendMessageStreamLogic(cancelCtx, svc.NewServiceContext(c)).SendMessageStream(request, &cancelOnMeta{cancel: cancel}); err != context.Canceled {
			t.Fatalf("首帧后取消异常 %v", err)
		}
		if hits.Load() != before {
			t.Fatal("取消后仍发送至上游")
		}
		request.RequestId = uuid.NewString()
		if err := limited.SendMessageStream(request, new(capture)); err != nil {
			t.Fatal(err)
		}
		request.RequestId = uuid.NewString()
		requireCode(t, limited.SendMessageStream(request, new(capture)), 429)
		request.AppVersion = 1
		requireCode(t, limited.SendMessageStream(request, new(capture)), 409)
		if hits.Load() != before+1 {
			t.Fatal("超额或重复请求调用了上游")
		}
		_, err = lookup.GetRequest(&aipb.LookupRequest{Actor: admin, RequestId: request.RequestId})
		requireCode(t, err, 404)
	}
	g.RoleIds = []int64{}
	if _, err := grant.GrantRoles(g); err != nil {
		t.Fatal(err)
	}
	checkAccess(false)
	msg.RequestId = uuid.NewString()
	requireCode(t, send.SendMessageStream(msg, new(capture)), 409)
	previousName := req.Name
	req.Id, req.Version, req.Enabled, req.Name = app.Id, 3, false, "更名后的助手"
	if _, err := save.SaveApp(req); err != nil {
		t.Fatal(err)
	}
	filter.DeptId = 0
	stats, err = calls.ListCalls(filter)
	if err != nil || len(stats.List) != 1 || stats.List[0].AppName != previousName {
		t.Fatalf("撤权后部门调用快照异常 %v", err)
	}
	var optionName string
	for _, option := range stats.Apps {
		if option.Id == app.Id {
			optionName = option.Name
		}
	}
	if optionName != previousName {
		t.Fatal("部门审计筛选项不应暴露未在该部门使用的新名称")
	}
	requireCode(t, send.SendMessageStream(msg, new(capture)), 404)
	if _, err := NewDeleteAppLogic(ctx, s).DeleteApp(&aipb.AppRequest{Actor: admin, Id: app.Id, Version: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.App(ctx, app.Id); err != model.ErrNotFound {
		t.Fatal("删除后仍可用")
	}
}

func reserveOnce(t *testing.T, ctx context.Context, store *model.Store, sc model.Scope, appId, threadId int64) model.Reservation {
	t.Helper()
	type attempt struct {
		entry model.Reservation
		err   error
	}
	results := make(chan attempt, 6)
	start := make(chan struct{})
	for range cap(results) {
		go func() {
			<-start
			r, err := store.Reserve(ctx, sc, appId, threadId, uuid.NewString(), "并发", "", nil)
			results <- attempt{r, err}
		}()
	}
	close(start)
	var winner model.Reservation
	count := 0
	for range cap(results) {
		a := <-results
		if a.err == nil {
			count++
			winner = a.entry
		} else if a.err != model.ErrConflict {
			t.Error(a.err)
		}
	}
	if count != 1 {
		t.Fatalf("同会话并发认领成功数 %d，期望 1", count)
	}
	return winner
}

func TestCallOutcome(t *testing.T) {
	if state, _ := outcome(context.DeadlineExceeded); state != "timeout" {
		t.Fatal(state)
	}
	if state, _ := outcome(context.Canceled); state != "cancelled" {
		t.Fatal(state)
	}
	if state, _ := outcome(nil); state != "succeeded" {
		t.Fatal(state)
	}
	if _, _, err := pageBounds(1, 101); err == nil {
		t.Fatal("分页过大")
	}
}
