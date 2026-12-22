package xerr

import (
	"context"
	"net/http"
	"strconv"
	"sync/atomic"

	"github.com/zeromicro/go-zero/core/metric"
)

// 业务失败指标和作为分母的 HTTP 请求总数使用相同的采集开关。
var apiErrorTotal = metric.NewCounterVec(&metric.CounterVecOpts{
	Namespace: "gozero_admin",
	Subsystem: "api",
	Name:      "errors_total",
	Help:      "api business error count by business code and source.",
	Labels:    []string{"code", "source"},
})

type errorMetricKey struct{}

type errorMetric struct {
	code   uint32
	source string
}

// WithAPIErrorMetrics 等框架决定返回缓冲响应还是超时响应后，每个请求最多计一次。
func WithAPIErrorMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var pending atomic.Pointer[errorMetric]
		ctx := context.WithValue(r.Context(), errorMetricKey{}, &pending)
		next.ServeHTTP(w, r.WithContext(ctx))
		if final := pending.Load(); final != nil {
			apiErrorTotal.Inc(strconv.FormatUint(uint64(final.code), 10), final.source)
		}
	})
}

func observeAPIError(ctx context.Context, err error, code uint32, source string) {
	pending, _ := ctx.Value(errorMetricKey{}).(*atomic.Pointer[errorMetric])
	if pending == nil {
		return
	}
	event := &errorMetric{code: code, source: source}
	// go-zero 超时分支直接传入 ctx.Err()。其余调用只记录首个错误，迟到结果不能覆盖超时。
	if err != nil && err == ctx.Err() {
		pending.Store(event)
	} else {
		pending.CompareAndSwap(nil, event)
	}
}
