package handler

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/router"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/client/aiservice"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/grpc"
)

// 复用端到端测试的临时应用和授权，数据随应用按本轮 ID 清理。
func checkThreadCursors(t *testing.T, db *sql.DB, appId int64, admin, member gatewayHTTP) {
	admin.t, member.t = t, t
	insert := func(query string, args ...any) int64 {
		t.Helper()
		res, err := db.ExecContext(t.Context(), query, args...)
		if err != nil {
			t.Fatal("写入临时分页数据失败")
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal("读取临时记录编号失败")
		}
		return id
	}
	const base = "/v1/sys/ai/threads"
	const newer, older = "2025-01-01 08:00:00", "2025-01-01 07:59:59"
	keyword := uuid.NewString()
	addThread := func(owner, dept int, at string) int64 {
		return insert("INSERT INTO ai_thread(app_id,app_version,owner_id,dept_id,title,updated_at) VALUES(?,2,?,?,?,?)",
			appId, owner, dept, keyword, at)
	}
	// 后插入的较大编号排在更早一秒，同一秒内再按编号倒序。
	a, b, c := addThread(2, 2, newer), addThread(2, 2, newer), addThread(2, 2, newer)
	d, e, f := addThread(2, 2, older), addThread(2, 2, older), addThread(2, 2, older)
	otherUser, otherDept := addThread(1, 2, newer), addThread(2, 1, newer)
	list := func(query string, total int64, more bool, want ...int64) string {
		t.Helper()
		var resp types.AiThreadsResp
		member.json("GET", base+"?page_size=2&keyword="+keyword+query, "", xerr.SUCCESS, &resp)
		if resp.Total != total || resp.HasMore != more || len(resp.List) != len(want) {
			t.Fatalf("会话总数、续查标记或页长错误，实际为 %d、%t、%d", resp.Total, resp.HasMore, len(resp.List))
		}
		for i, id := range want {
			if resp.List[i].Id != id {
				t.Fatalf("会话第 %d 项编号为 %d，期望 %d", i, resp.List[i].Id, id)
			}
		}
		if len(want) == 0 {
			return ""
		}
		last := resp.List[len(want)-1]
		return fmt.Sprintf("&before_updated_at=%d&before_id=%d", last.UpdatedAt, last.Id)
	}
	cursor := list("", 6, true, c, b)
	if cursor != fmt.Sprintf("&before_updated_at=%d&before_id=%d", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Unix(), b) {
		t.Fatal("会话更新时间未按连接时区转换为 Unix 秒")
	}
	addThread(2, 2, newer)
	next := list(cursor, 7, true, a, f)
	end := list(next+"&page=1", 7, false, e, d)
	list(end, 7, false)
	list("&page=2", 7, true, b, a)

	addMessage := func() int64 {
		return insert(`INSERT INTO ai_call(request_id,app_id,app_name,platform,thread_id,owner_id,dept_id,status)
 VALUES(?,?,'cursor','ragflow',?,2,2,'succeeded')`, uuid.NewString(), appId, c)
	}
	history := func(query string, total int64, more bool, want ...int64) string {
		t.Helper()
		var resp types.AiThreadResp
		member.json("GET", fmt.Sprintf("%s/%d?page_size=2%s", base, c, query), "", xerr.SUCCESS, &resp)
		if resp.Thread.Id != c || resp.Total != total || resp.HasMore != more || len(resp.List) != len(want) {
			t.Fatalf("消息总数、续查标记或页长错误，实际为 %d、%t、%d", resp.Total, resp.HasMore, len(resp.List))
		}
		for i, id := range want {
			if resp.List[i].Id != id {
				t.Fatalf("消息第 %d 项编号为 %d，期望 %d", i, resp.List[i].Id, id)
			}
		}
		if len(want) == 0 {
			return ""
		}
		return fmt.Sprintf("&before_id=%d", resp.List[0].Id)
	}
	m1, m2, m3, m4, m5 := addMessage(), addMessage(), addMessage(), addMessage(), addMessage()
	before := history("", 5, true, m4, m5)
	addMessage()
	prev := history(before, 6, true, m2, m3)
	first := history(prev, 6, false, m1)
	history(first, 6, false)
	history("&page=2", 6, true, m3, m4)
	for _, id := range []int64{otherUser, otherDept} {
		member.json("GET", fmt.Sprintf("%s/%d?page_size=2%s", base, id, before), "", xerr.NOT_FOUND, nil)
	}
	admin.json("PUT", fmt.Sprintf("/v1/sys/ai/apps/%d/roles", appId), `{"version":2,"role_ids":[]}`, xerr.SUCCESS, nil)
	list(cursor, 0, false)
	member.json("GET", fmt.Sprintf("%s/%d?page_size=2%s", base, c, before), "", xerr.NOT_FOUND, nil)
}

type threadRouteClient struct {
	aiservice.AiService
	threads atomic.Pointer[aipb.ThreadsRequest]
	history atomic.Pointer[aipb.ThreadRequest]
}

func (c *threadRouteClient) ListThreads(_ context.Context, req *aipb.ThreadsRequest, _ ...grpc.CallOption) (*aipb.ThreadsResponse, error) {
	c.threads.Store(req)
	return &aipb.ThreadsResponse{Total: 8, HasMore: true}, nil
}

func (c *threadRouteClient) GetThread(_ context.Context, req *aipb.ThreadRequest, _ ...grpc.CallOption) (*aipb.ThreadResponse, error) {
	c.history.Store(req)
	return &aipb.ThreadResponse{Thread: &aipb.Thread{Id: req.Id}, Total: 9, HasMore: true}, nil
}

func TestRegisteredAIThreadCursors(t *testing.T) {
	installRouteResponseHandlers(t)
	client := &threadRouteClient{}
	mux := router.NewRouter()
	for _, route := range registeredAIRoutes(t, &svc.ServiceContext{AiRpc: client, Validator: svc.NewValidator()}) {
		if err := mux.Handle(route.Method, route.Path, route.Handler); err != nil {
			t.Fatal(err)
		}
	}
	gateway := newAIGatewayHTTP(t, mux, 7, 3)
	const base = "/v1/sys/ai/threads"
	for _, path := range []string{
		"?before_id=1", "?before_updated_at=1", "?before_updated_at=0&before_id=1",
		"?before_updated_at=1&before_id=0", "?before_updated_at=1&before_id=-1",
		"?before_updated_at=253402272000&before_id=1", "?before_updated_at=1&before_id=1&page=2",
		"/4?before_id=0", "/4?before_id=-1", "/4?before_id=x", "/4?before_id=1&page=2",
	} {
		gateway.json("GET", base+path, "", xerr.REQUEST_PARAM_ERROR, nil)
	}
	if client.threads.Load() != nil || client.history.Load() != nil {
		t.Fatal("非法游标不应发往 RPC")
	}
	var threads types.AiThreadsResp
	gateway.json("GET", base+"?keyword=demo&page_size=2&before_updated_at=1720000000&before_id=5", "", xerr.SUCCESS, &threads)
	req := client.threads.Load()
	if req == nil || req.Actor.UserId != 7 || req.Actor.DeptId != 3 || req.Keyword != "demo" || req.PageSize != 2 ||
		req.GetBeforeUpdatedAt() != 1720000000 || req.GetBeforeId() != 5 || !threads.HasMore || threads.Total != 8 {
		t.Fatal("会话列表未保留身份、筛选、游标或分页信息")
	}
	var history types.AiThreadResp
	gateway.json("GET", base+"/4?page=1&page_size=3&before_id=6", "", xerr.SUCCESS, &history)
	h := client.history.Load()
	if h == nil || h.Id != 4 || h.PageSize != 3 || h.GetBeforeId() != 6 || history.Thread.Id != 4 || !history.HasMore || history.Total != 9 {
		t.Fatal("消息列表未保留会话、游标或分页信息")
	}
	gateway.json("GET", base+"?page=2", "", xerr.SUCCESS, nil)
	gateway.json("GET", base+"/4?page=2", "", xerr.SUCCESS, nil)
	req, h = client.threads.Load(), client.history.Load()
	if req.Page != 2 || h.Page != 2 || req.BeforeId != nil || req.BeforeUpdatedAt != nil || h.BeforeId != nil {
		t.Fatal("按页码读取时不应附加游标")
	}
}
