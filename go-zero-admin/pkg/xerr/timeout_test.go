package xerr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zeromicro/go-zero/core/breaker"
	"github.com/zeromicro/go-zero/core/metric"
	"github.com/zeromicro/go-zero/rest/handler"
	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type errorCounter struct {
	metric.CounterVec
	events []string
}

func (c *errorCounter) Inc(labels ...string) {
	c.events = append(c.events, labels[0]+"/"+labels[1])
}

func TestAPIErrorCountMatchesTimeoutResponse(t *testing.T) {
	original := apiErrorTotal
	counter := &errorCounter{}
	apiErrorTotal = counter
	httpx.SetErrorHandlerCtx(Handler)
	t.Cleanup(func() {
		apiErrorTotal = original
		httpx.SetErrorHandlerCtx(nil)
	})

	// 业务错误可能先写入超时中间件的缓冲区，也可能在超时响应之后才返回。
	for _, early := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			release := make(chan struct{})
			h := handler.TimeoutHandler(time.Second)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !early {
					<-release
				}
				httpx.ErrorCtx(r.Context(), w, breaker.ErrServiceUnavailable)
				if early {
					<-release
				}
			}))
			counter.events = nil
			w := httptest.NewRecorder()
			WithAPIErrorMetrics(h).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			close(release)
			synctest.Wait()
			if w.Code != http.StatusOK || !slices.Equal(counter.events, []string{"504/timeout_or_cancel"}) {
				t.Errorf("超时响应 HTTP %d，实际错误计数 %v", w.Code, counter.events)
			}
		})
	}
	counter.events = nil
	// HTTP 指标中间件未启用时，不单独增加失败计数。
	Handler(t.Context(), breaker.ErrServiceUnavailable)
	h := WithAPIErrorMetrics(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/busy" {
			httpx.ErrorCtx(r.Context(), w, breaker.ErrServiceUnavailable)
		}
	}))
	for _, path := range []string{"/ok", "/busy", "/busy"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	if !slices.Equal(counter.events, []string{"503/rpc_transport", "503/rpc_transport"}) {
		t.Errorf("普通请求计数错误 %v", counter.events)
	}
}

func TestNewDBError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code uint32
	}{
		{fmt.Errorf("query: %w", context.DeadlineExceeded), REQUEST_TIMEOUT},
		{fmt.Errorf("query: %w", context.Canceled), REQUEST_CANCELED},
		{fmt.Errorf("internal"), DB_ERROR},
		{nil, DB_ERROR},
	} {
		err := NewDBError(tc.err)
		if err.GetErrCode() != tc.code || err.GetErrMsg() != MapErrMsg(tc.code) {
			t.Fatalf("查询错误未安全映射为 %d，实际 %v", tc.code, err)
		}
	}
}

func TestRequestInterruptionIsNotBadInput(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code uint32
	}{
		{fmt.Errorf("deadline: %w", context.DeadlineExceeded), REQUEST_TIMEOUT},
		{context.Canceled, REQUEST_CANCELED},
		{status.Error(codes.DeadlineExceeded, "deadline"), REQUEST_TIMEOUT},
		{status.Error(codes.Canceled, "cancel"), REQUEST_CANCELED},
		{fmt.Errorf("malformed"), REQUEST_PARAM_ERROR},
	} {
		code, v := Handler(t.Context(), tc.err)
		if code != http.StatusOK || v.(map[string]any)["code"] != tc.code {
			t.Fatalf("unexpected mapping %v: %d %v", tc.err, code, v)
		}
	}
}
