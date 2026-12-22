package observability

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/metric"
	"github.com/zeromicro/go-zero/core/prometheus"
	"github.com/zeromicro/go-zero/rest/handler"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type latencyRecorder struct {
	metric.HistogramVec
	calls int
	group string
	ms    float64
}

func (r *latencyRecorder) ObserveFloat(ms float64, labels ...string) {
	r.calls++
	r.group, r.ms = labels[0], ms
}

func TestLatencyGroups(t *testing.T) {
	for path, want := range map[string]string{
		"/v1/sys/user/list":             "http_default",
		"/v1/sys/file/upload":           "http_upload",
		"/v1/sys/file/upload-multipart": "http_upload",
		"/v1/sys/tenant/:id":            "http_tenant",
		"/v1/app/profile":               "http_app",
		"/v1/sys/ai/messages/stream":    "http_other",
		"/v1/sys/ai/apps":               "http_other",
		"/v1/sys/file/:id/download":     "http_other",
	} {
		if got := httpGroup(path); got != want {
			t.Errorf("路径 %s 分组 %s，预期 %s", path, got, want)
		}
	}
}

func TestLatencyMeasurement(t *testing.T) {
	prometheus.Enable()
	original := duration
	httpx.SetErrorHandlerCtx(xerr.Handler)
	t.Cleanup(func() {
		duration = original
		httpx.SetErrorHandlerCtx(nil)
	})
	synctest.Test(t, func(t *testing.T) {
		recorder := &latencyRecorder{}
		duration = recorder
		for _, enabled := range []bool{false, true} {
			router := NewHTTPRouter(enabled)
			h := handler.TimeoutHandler(3 * time.Second)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if pathvar.Vars(r)["id"] != "download" {
					t.Error("路由参数丢失")
				}
				time.Sleep(5 * time.Second)
			}))
			if err := router.Handle(http.MethodGet, "/v1/sys/user/:id", h); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/sys/user/download", nil))
			var body struct{ Code uint32 }
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || body.Code != xerr.REQUEST_TIMEOUT {
				t.Fatalf("监控开关 %v，超时响应 HTTP %d，业务码 %d，错误 %v", enabled, w.Code, body.Code, err)
			}
			if !enabled && recorder.calls != 0 {
				t.Fatalf("未启用监控却采集了 %d 次", recorder.calls)
			}
		}
		if recorder.calls != 1 || recorder.group != "http_default" || recorder.ms != 3000 {
			t.Fatalf("应按路由模板统计一次实际超时，得到 %+v", recorder)
		}
		failure := errors.New("业务拒绝")
		resp, err := unaryLatency(t.Context(), "input", nil, func(ctx context.Context, req any) (any, error) {
			time.Sleep(30*time.Second + time.Millisecond)
			return req, failure
		})
		if resp != "input" || err != failure || recorder.calls != 2 || recorder.group != "rpc" || recorder.ms != 30001 {
			t.Fatalf("一元 RPC 结果或计时异常 %v %v %+v", resp, err, recorder)
		}
	})
}
