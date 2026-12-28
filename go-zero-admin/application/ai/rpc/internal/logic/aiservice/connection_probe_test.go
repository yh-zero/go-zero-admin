package aiservicelogic

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

func TestConnectionProbe(t *testing.T) {
	dsn := gatewayDSN(t)
	ctx := t.Context()
	key, upstreamMessage := uuid.NewString(), uuid.NewString()
	var reads atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.Method != http.MethodGet {
			t.Error("测试连接只能使用只读请求")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, upstreamMessage, http.StatusUnauthorized)
			return
		}
		switch r.URL.RequestURI() {
		case "/v1/info":
			fmt.Fprint(w, `{"name":"本地助手","mode":"chat"}`)
		case "/api/v1/datasets?page=1&page_size=1":
			fmt.Fprint(w, `{"code":0,"data":[]}`)
		default:
			t.Error("连接测试不应读取表单、探测版本或调用模型")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mock.Close()
	cfg := config.Config{InstanceId: uuid.NewString(), AllowedBases: mock.URL, ConnectionKey: base64.StdEncoding.EncodeToString(randomKey())}
	cfg.Mysql.DataSource = dsn
	s := svc.NewServiceContext(cfg)
	save := NewSaveConnectionLogic(ctx, s)
	admin := &aipb.Actor{UserId: 1, DeptId: 1}
	before, err := s.Store.Connections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	request := func() *aipb.SaveConnectionRequest {
		return &aipb.SaveConnectionRequest{Actor: admin, TestOnly: true, BaseUrl: " " + mock.URL + "/ ", Platform: "dify", Protocol: "dify", ApiKey: key}
	}
	for _, tc := range []struct {
		name string
		set  func(*aipb.SaveConnectionRequest)
		code uint32
	}{
		{"无管理权限", func(r *aipb.SaveConnectionRequest) { r.Actor = &aipb.Actor{UserId: 2, DeptId: 2} }, 403},
		{"创建缺少名称", func(r *aipb.SaveConnectionRequest) { r.TestOnly = false }, 400},
		{"测试带名称", func(r *aipb.SaveConnectionRequest) { r.Name = uuid.NewString() }, 400},
		{"测试启用", func(r *aipb.SaveConnectionRequest) { r.Enabled = true }, 400},
		{"缺少密钥", func(r *aipb.SaveConnectionRequest) { r.ApiKey = "" }, 400},
		{"非法密钥", func(r *aipb.SaveConnectionRequest) { r.ApiKey += "\r\n" }, 400},
		{"协议不匹配", func(r *aipb.SaveConnectionRequest) { r.Protocol = "v1" }, 400},
		{"地址前缀不匹配", func(r *aipb.SaveConnectionRequest) { r.BaseUrl = mock.URL + "/other" }, 400},
		{"未预设内网地址", func(r *aipb.SaveConnectionRequest) { r.BaseUrl = "https://127.0.0.1" }, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request()
			tc.set(req)
			_, err := save.SaveConnection(req)
			requireCode(t, err, tc.code)
		})
	}
	if reads.Load() != 0 {
		t.Fatal("非法请求不应接触上游")
	}
	wrong := request()
	wrong.ApiKey = uuid.NewString()
	_, err = save.SaveConnection(wrong)
	code, msg, ok := xerr.FromGRPCError(err)
	if !ok || code != xerr.REQUEST_PARAM_ERROR || !strings.Contains(msg, "密钥") ||
		strings.Contains(msg, wrong.ApiKey) || strings.Contains(msg, upstreamMessage) || strings.Contains(msg, mock.URL) {
		t.Fatal("密钥错误应返回安全提示，不能影响后台登录状态")
	}
	rag := request()
	rag.Platform, rag.Protocol = "ragflow", "auto"
	for _, req := range []*aipb.SaveConnectionRequest{request(), rag} {
		if out, err := save.SaveConnection(req); err != nil || out == nil {
			t.Fatal("测试连接未返回成功结果")
		}
	}
	after, err := s.Store.Connections(ctx)
	if err != nil || !reflect.DeepEqual(before, after) || reads.Load() != 3 {
		t.Fatal("每次测试只允许一次元数据请求，且不能写入连接")
	}

	create := request()
	create.TestOnly, create.Name, create.Enabled = false, uuid.NewString(), true
	if _, err := save.SaveConnection(create); err != nil {
		t.Fatal(err)
	}
	db := sqlx.NewMysql(dsn)
	defer func() {
		if _, err := db.ExecCtx(ctx, "DELETE FROM ai_connection WHERE name=?", create.Name); err != nil {
			t.Error("清理临时连接失败")
		}
	}()
	row, err := s.Store.Connection(ctx, create.Name)
	if err != nil || row.BaseUrl != mock.URL || row.Enabled != 1 || reads.Load() != 3 {
		t.Fatal("正常保存应规范化地址，不能隐式发起连接测试")
	}
	update := &aipb.SaveConnectionRequest{Actor: admin, Id: row.Id, Version: row.Version, Protocol: "dify", TestOnly: true}
	_, err = save.SaveConnection(update)
	requireCode(t, err, 400)
	// 运维移除预设地址后，原连接只能单独停用，不能再次启用或轮换密钥。
	cfg.AllowedBases = ""
	restricted := NewSaveConnectionLogic(ctx, svc.NewServiceContext(cfg))
	update.TestOnly = false
	if _, err := restricted.SaveConnection(update); err != nil {
		t.Fatal(err)
	}
	update.Version++
	update.Enabled = true
	_, err = restricted.SaveConnection(update)
	requireCode(t, err, 400)
	update.Enabled, update.ApiKey = false, uuid.NewString()
	_, err = restricted.SaveConnection(update)
	requireCode(t, err, 400)
	got, err := s.Store.Connection(ctx, create.Name)
	if err != nil || got.Enabled != 0 || got.Version != update.Version || got.ApiKeyEncrypted != row.ApiKeyEncrypted || reads.Load() != 3 {
		t.Fatal("地址失效后的停用、拒绝更新或调用次数不符")
	}
}
