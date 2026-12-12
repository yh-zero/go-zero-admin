package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest/handler"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/auditservice"
	"go-zero-admin/pkg/worker"
	"google.golang.org/grpc"
)

type blockedAudit struct {
	auditservice.AuditService
	started chan *adminpb.CreateAuditLogRequest
	release chan struct{}
}

func (b *blockedAudit) CreateAuditLog(ctx context.Context, req *adminpb.CreateAuditLogRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	select {
	case b.started <- req:
	default:
	}
	select {
	case <-b.release:
		return &adminpb.NoDataResponse{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func TestAuditDoesNotDelayWriteOrLoseIdentity(t *testing.T) {
	b := &blockedAudit{started: make(chan *adminpb.CreateAuditLogRequest, 2), release: make(chan struct{})}
	q := NewAuditQueue(b)
	defer q.Stop()
	defer close(b.release)
	endpoint := Audit(q)(func(w http.ResponseWriter, r *http.Request) {
		MarkAuditIdentity(r.Context(), 7, "test", 5)
		if r.URL.Path == "/bad" {
			MarkAuditError(r.Context())
		}
		_, _ = w.Write([]byte("ok"))
	})
	h := handler.TimeoutHandler(200 * time.Millisecond)(endpoint)
	for i, path := range []string{"/ok", "/bad"} {
		start := time.Now().Unix()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		end := time.Now().Unix()
		if w.Code != 200 || w.Body.String() != "ok" {
			t.Fatal("审计阻塞业务响应")
		}
		select {
		case req := <-b.started:
			if req.OccurredAt < start || req.OccurredAt > end {
				t.Fatal("操作时间必须在写请求返回前确定")
			}
			if req.Result != int32(i+1) || req.Actor.DeptId != 5 || req.Actor.UserId != 7 {
				t.Fatal("审计身份或结果不符")
			}
		case <-time.After(time.Second):
			t.Fatal("未发送审计")
		}
	}
	for range worker.AuditCapacity {
		if !q.Submit(&adminpb.CreateAuditLogRequest{}) {
			t.Fatal("队列提前满")
		}
	}
	if q.Submit(&adminpb.CreateAuditLogRequest{}) {
		t.Fatal("队列满时不可无限扩容")
	}
	if boundedAuditText(strings.Repeat("中", 513), 512) != strings.Repeat("中", 512) {
		t.Fatal("字段截断不完整")
	}
}
func TestAuditStopRejectsLateSubmission(t *testing.T) {
	b := &blockedAudit{started: make(chan *adminpb.CreateAuditLogRequest, 1), release: make(chan struct{})}
	close(b.release)
	q := NewAuditQueue(b)
	q.Submit(&adminpb.CreateAuditLogRequest{})
	q.Stop()
	if len(b.started) != 1 || q.Submit(&adminpb.CreateAuditLogRequest{}) {
		t.Fatal("停机应排空已接收请求并拒绝迟到提交")
	}
}
