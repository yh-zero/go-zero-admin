package aiservicelogic

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestManagedConnection(t *testing.T) {
	ctx := t.Context()
	dsn := gatewayDSN(t)
	key := uuid.NewString()
	var runs, reads atomic.Int32
	duringSync := make(chan func() int, 1)
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("未按连接注入密钥")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/v1/info":
			reads.Add(1)
			fmt.Fprint(w, `{"name":"天气","mode":"workflow"}`)
		case "/v1/parameters":
			reads.Add(1)
			select {
			case change := <-duringSync:
				if status := change(); status != http.StatusOK {
					w.WriteHeader(status)
					return
				}
			default:
			}
			fmt.Fprint(w, `{"user_input_form":[{"number":{"variable":"days","required":true}},{"select":{"variable":"lang","options":["zh","en"]}},{"text-input":{"variable":"query"}}]}`)
		case "/v1/workflows/run":
			runs.Add(1)
			var body struct {
				Inputs map[string]any
				User   string
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Inputs["days"] != float64(3) || body.Inputs["lang"] != "zh" || body.Inputs["query"] != "问题" || body.User == "" {
				t.Error("参数或身份传递不正确")
			}
			fmt.Fprint(w, "data: "+`{"event":"workflow_finished","data":{"status":"succeeded","outputs":{"text":"结果"}}}`+"\n\n")
		default:
			t.Error("未知请求")
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	c := config.Config{InstanceId: uuid.NewString(), AllowedBases: mock.URL, ConnectionKey: base64.StdEncoding.EncodeToString(randomKey())}
	c.Mysql.DataSource = dsn
	c.Connections = []config.Connection{{Name: "existing", Platform: "dify", BaseUrl: mock.URL, ApiKey: key}}
	s := svc.NewServiceContext(c)
	db := sqlx.NewMysql(dsn)
	admin := &aipb.Actor{UserId: 1, DeptId: 1}
	save := NewSaveConnectionLogic(ctx, s)
	in := &aipb.SaveConnectionRequest{Actor: admin, Name: "existing", Platform: "dify", BaseUrl: mock.URL, Enabled: true, ApiKey: key, Protocol: "dify"}
	_, err := save.SaveConnection(in)
	requireCode(t, err, 409)
	in.Name = uuid.NewString()
	in.BaseUrl = mock.URL + "/extra"
	_, err = save.SaveConnection(in)
	requireCode(t, err, 400)
	in.BaseUrl = mock.URL
	if _, err := save.SaveConnection(in); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.ExecCtx(ctx, "DELETE FROM ai_connection WHERE name=?", in.Name); err != nil {
			t.Error(err)
		}
	}()
	row, err := s.Store.Connection(ctx, in.Name)
	if err != nil || row.ApiKeyEncrypted == "" || strings.Contains(row.ApiKeyEncrypted, key) {
		t.Fatal("密文存储异常")
	}
	other := c
	other.InstanceId = uuid.NewString()
	if _, err := svc.NewServiceContext(other).Open(row); err == nil {
		t.Fatal("跨实例解密")
	}
	list, err := NewListConnectionsLogic(ctx, s).ListConnections(admin)
	if err != nil || !list.Editable || len(list.List) < 2 || strings.Contains(protojson.Format(list), key) || strings.Contains(protojson.Format(list), row.ApiKeyEncrypted) {
		t.Fatal("连接列表错误或包含敏感字段")
	}
	resources, err := NewListResourcesLogic(ctx, s).ListResources(&aipb.ResourcesRequest{Actor: admin, ConnectionName: in.Name})
	if err != nil || len(resources.List) != 1 || len(resources.List[0].Fields) != 3 || runs.Load() != 0 {
		t.Fatal("只读发现失败", err)
	}
	apps := NewSaveAppLogic(ctx, s)
	req := &aipb.SaveAppRequest{Actor: admin, ConnectionName: in.Name, Kind: "workflow", Name: in.Name, Enabled: true, SyncFields: true, Constants: map[string]string{"lang": "zh"}}
	req.ConnectionId, req.ConnectionVersion = resources.ConnectionId, resources.ConnectionVersion+1
	_, err = apps.SaveApp(req)
	requireCode(t, err, 409)
	req.ConnectionVersion = resources.ConnectionVersion
	// 快照仍有效但当前实例无法解密时，应保留配置故障，不能提示重新发现。
	_, err = NewSaveAppLogic(ctx, svc.NewServiceContext(other)).SaveApp(req)
	requireCode(t, err, 503)
	app, err := apps.SaveApp(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, q := range []string{"DELETE FROM ai_call WHERE app_id=?", "DELETE FROM ai_thread WHERE app_id=?", "DELETE FROM ai_app_role WHERE app_id=?", "DELETE FROM ai_app WHERE id=?"} {
			if _, err := db.ExecCtx(ctx, q, app.Id); err != nil {
				t.Error(err)
			}
		}
	}()
	del := NewDeleteConnectionLogic(ctx, s)
	_, err = del.DeleteConnection(&aipb.AppRequest{Actor: admin, Id: row.Id, Version: 1})
	requireCode(t, err, 409)
	if _, err := NewGrantRolesLogic(ctx, s).GrantRoles(&aipb.GrantRequest{Actor: admin, Id: app.Id, Version: 1, RoleIds: []int64{1}}); err != nil {
		t.Fatal(err)
	}
	req.Id, req.Version, req.SyncFields, req.Constants = app.Id, 2, false, nil
	if _, err := apps.SaveApp(req); err != nil {
		t.Fatal(err)
	}
	ws, err := NewGetWorkspaceLogic(ctx, s).GetWorkspace(admin)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range ws.List {
		if v.Id == app.Id {
			found = true
			if !v.Synced || len(v.Fields) != 2 || len(v.Constants) != 0 {
				t.Fatal("工作台不应返回固定项")
			}
		}
	}
	if !found {
		t.Fatal("新应用不可见")
	}
	// 另一个已启动的实例也必须立即看到连接启停和版本，不允许客户端缓存扩大权限。
	peer := svc.NewServiceContext(c)
	send := NewSendMessageStreamLogic(ctx, peer)
	message := &aipb.SendMessageRequest{Actor: admin, AppId: app.Id, RequestId: uuid.NewString(), Question: "问题"}
	for _, values := range []map[string]string{nil, {"days": "3", "lang": "en"}, {"days": "3", "unknown": "1"}, {"days": "NaN"}} {
		message.Inputs = values
		requireCode(t, send.SendMessageStream(message, new(capture)), 400)
	}
	message.Inputs = map[string]string{"days": "3"}
	message.AppVersion = 2
	requireCode(t, send.SendMessageStream(message, new(capture)), 409)
	message.AppVersion = 3
	stream := new(capture)
	if err := send.SendMessageStream(message, stream); err != nil || len(stream.frames) < 2 || stream.frames[len(stream.frames)-1].Type != "done" || runs.Load() != 1 || reads.Load() != 4 {
		t.Fatal("认领或调用次数不符", err)
	}
	update := &aipb.SaveConnectionRequest{Id: row.Id, Actor: admin, Version: 1, Protocol: "dify"}
	if _, err := save.SaveConnection(update); err != nil {
		t.Fatal(err)
	}
	_, err = save.SaveConnection(update)
	requireCode(t, err, 409)
	message.RequestId = uuid.NewString()
	requireCode(t, send.SendMessageStream(message, new(capture)), 404)
	req.Version = 3
	_, err = apps.SaveApp(req)
	requireCode(t, err, 409)
	req.ConnectionId, req.ConnectionVersion = 0, 0
	_, err = apps.SaveApp(req)
	requireCode(t, err, 503)
	// 停用连接期间允许撤下单个应用，但不能伪装成停用来编辑。
	req.Enabled = false
	req.Name = "试图修改"
	_, err = apps.SaveApp(req)
	requireCode(t, err, 409)
	req.Name = in.Name
	if _, err = apps.SaveApp(req); err != nil {
		t.Fatal(err)
	}
	update.Version, update.Enabled = 2, true
	if _, err := save.SaveConnection(update); err != nil {
		t.Fatal(err)
	}
	requireCode(t, send.SendMessageStream(message, new(capture)), 404)
	req.Version, req.Enabled = 4, true
	if _, err = apps.SaveApp(req); err != nil {
		t.Fatal(err)
	}
	message.AppVersion = 5
	if err := send.SendMessageStream(message, new(capture)); err != nil || runs.Load() != 2 || reads.Load() != 4 {
		t.Fatal("恢复连接失败", err)
	}
	update.Version, update.ApiKey = 3, uuid.NewString()
	if _, err := save.SaveConnection(update); err != nil {
		t.Fatal(err)
	}
	result, err := NewListAppsLogic(ctx, s).ListApps(&aipb.AppsRequest{Actor: admin, Keyword: in.Name})
	if err != nil || len(result.List) != 1 || result.List[0].Enabled || len(result.List[0].RoleIds) != 0 || result.List[0].Synced || result.List[0].Version != 6 {
		t.Fatal("密钥轮换后仍沿用原配置或权限", err)
	}
	message.RequestId = uuid.NewString()
	requireCode(t, send.SendMessageStream(message, new(capture)), 404)
	if err := s.Store.Delete(ctx, app.Id, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := del.DeleteConnection(&aipb.AppRequest{Actor: admin, Id: row.Id, Version: 4}); err != nil {
		t.Fatal(err)
	}
	_, err = NewListResourcesLogic(ctx, peer).ListResources(&aipb.ResourcesRequest{Actor: admin, ConnectionName: in.Name})
	requireCode(t, err, 503)
	req.Id, req.Version = 0, 0
	_, err = apps.SaveApp(req)
	requireCode(t, err, 503)
	req.ConnectionId, req.ConnectionVersion = resources.ConnectionId, resources.ConnectionVersion
	_, err = apps.SaveApp(req)
	requireCode(t, err, 409)
	if runs.Load() != 2 || reads.Load() != 4 {
		t.Fatal("连接失效后仍访问了上游")
	}
	// 同名重新接入也必须拒绝此前发现的资源。
	if _, err = save.SaveConnection(in); err != nil {
		t.Fatal(err)
	}
	_, err = apps.SaveApp(req)
	requireCode(t, err, 409)
	// 先通过快照校验，再在同步表单期间删除连接，覆盖事务内复核。
	fresh, err := NewListResourcesLogic(ctx, peer).ListResources(&aipb.ResourcesRequest{Actor: admin, ConnectionName: in.Name})
	if err != nil {
		t.Fatal(err)
	}
	req.ConnectionId, req.ConnectionVersion, req.SyncFields = fresh.ConnectionId, fresh.ConnectionVersion, true
	duringSync <- func() int {
		if _, err := del.DeleteConnection(&aipb.AppRequest{Actor: admin, Id: fresh.ConnectionId, Version: fresh.ConnectionVersion}); err != nil {
			t.Error(err)
		}
		return http.StatusOK
	}
	_, err = apps.SaveApp(req)
	requireCode(t, err, 409)
	if len(duringSync) != 0 {
		t.Fatal("保存未进入表单同步")
	}
	// 相同的上游拒绝，只有发现时的快照已失效才是连接冲突。
	if _, err = save.SaveConnection(in); err != nil {
		t.Fatal(err)
	}
	next, err := NewListResourcesLogic(ctx, peer).ListResources(&aipb.ResourcesRequest{Actor: admin, ConnectionName: in.Name})
	if err != nil {
		t.Fatal(err)
	}
	req.ConnectionId, req.ConnectionVersion = next.ConnectionId, next.ConnectionVersion
	beforeSync := reads.Load()
	duringSync <- func() int { return http.StatusForbidden }
	_, err = apps.SaveApp(req)
	requireCode(t, err, 503)
	if len(duringSync) != 0 {
		t.Fatal("保存未进入表单同步")
	}
	duringSync <- func() int {
		_, err := save.SaveConnection(&aipb.SaveConnectionRequest{
			Actor: admin, Id: next.ConnectionId, Version: next.ConnectionVersion,
			Protocol: "dify", Enabled: true, ApiKey: uuid.NewString(),
		})
		if err != nil {
			t.Error(err)
		}
		return http.StatusForbidden
	}
	_, err = apps.SaveApp(req)
	requireCode(t, err, 409)
	if reads.Load() != beforeSync+4 || runs.Load() != 2 {
		t.Fatal("表单同步失败后不应重试上游或执行应用")
	}
	result, err = NewListAppsLogic(ctx, s).ListApps(&aipb.AppsRequest{Actor: admin, Keyword: in.Name})
	if err != nil || len(result.List) != 0 {
		t.Fatal("连接冲突时不应创建应用", err)
	}
}

func TestRagFlowConnectionProtocol(t *testing.T) {
	ctx := t.Context()
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/system/version":
			fmt.Fprint(w, `{"code":0,"data":{"version":"v1.1.0"}}`)
		case "GET /api/v1/datasets":
			fmt.Fprint(w, `{"code":0,"data":[{"id":"docs","name":"手册"}],"total":1}`)
		default:
			t.Error("发现或确认协议不应执行生成")
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	c := config.Config{InstanceId: uuid.NewString(), AllowedBases: mock.URL, ConnectionKey: base64.StdEncoding.EncodeToString(randomKey())}
	c.Mysql.DataSource = gatewayDSN(t)
	s := svc.NewServiceContext(c)
	admin := &aipb.Actor{UserId: 1, DeptId: 1}
	save := NewSaveConnectionLogic(ctx, s)
	name := uuid.NewString()
	if _, err := save.SaveConnection(&aipb.SaveConnectionRequest{Actor: admin, Name: name, Platform: "ragflow", BaseUrl: mock.URL, Enabled: true, ApiKey: uuid.NewString(), Protocol: "auto"}); err != nil {
		t.Fatal(err)
	}
	db := sqlx.NewMysql(c.Mysql.DataSource)
	defer func() {
		for _, sql := range []string{"DELETE FROM ai_app WHERE connection_name=?", "DELETE FROM ai_connection WHERE name=?"} {
			if _, err := db.ExecCtx(ctx, sql, name); err != nil {
				t.Error(err)
			}
		}
	}()
	resources := NewListResourcesLogic(ctx, s)
	req := &aipb.ResourcesRequest{Actor: admin, ConnectionName: name, Kind: "retrieval"}
	out, err := resources.ListResources(req)
	if err != nil || out.Protocol != "v1" || out.ConnectionVersion != 1 || len(out.List) != 1 || out.List[0].Id != "docs" {
		t.Fatal("协议探测失败", err)
	}
	apps := NewSaveAppLogic(ctx, s)
	app := &aipb.SaveAppRequest{Actor: admin, Name: name, ConnectionName: name, ConnectionId: out.ConnectionId, ConnectionVersion: out.ConnectionVersion, Kind: "retrieval", ExternalId: "docs"}
	_, err = apps.SaveApp(app)
	requireCode(t, err, 400)
	if _, err = save.SaveConnection(&aipb.SaveConnectionRequest{Actor: admin, Id: out.ConnectionId, Version: out.ConnectionVersion, Protocol: out.Protocol, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	_, err = apps.SaveApp(app)
	requireCode(t, err, 409)
	app.ConnectionVersion++
	if _, err = apps.SaveApp(app); err != nil {
		t.Fatal("确认协议后无法解密并绑定", err)
	}
}

func randomKey() []byte {
	var key [32]byte
	rand.Read(key[:])
	return key[:]
}

func TestInstanceIdentity(t *testing.T) {
	if upstreamUser("one", 1, 2, 3) == upstreamUser("two", 1, 2, 3) {
		t.Fatal("实例身份未隔离")
	}
}
