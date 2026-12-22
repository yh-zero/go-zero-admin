// Package observability 补充 go-zero 默认直方图未覆盖的长耗时区间。
package observability

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/metric"
	"github.com/zeromicro/go-zero/core/prometheus"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/router"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

// 告警阈值都落在有限桶上，最大阈值 30 秒以上仍须有有限桶。
var duration = metric.NewHistogramVec(&metric.HistogramVecOpts{
	Namespace: "gozero_admin",
	Name:      "request_duration_ms",
	Help:      "HTTP and unary RPC request duration in milliseconds.",
	Labels:    []string{"group"},
	Buckets:   []float64{1, 2, 5, 10, 25, 50, 100, 250, 500, 750, 1000, 2000, 3000, 5000, 10000, 15000, 20000, 30000, 45000, 60000, 120000},
})

type httpRouter struct {
	httpx.Router
	enabled bool
}

// NewHTTPRouter 沿用 go-zero 路由器，在注册时按路由模板分组，计时覆盖框架超时与降载。
func NewHTTPRouter(enabled bool) httpx.Router {
	return &httpRouter{Router: router.NewRouter(), enabled: enabled}
}

func (r *httpRouter) Handle(method, path string, h http.Handler) error {
	if !r.enabled || !prometheus.Enabled() {
		return r.Router.Handle(method, path, h)
	}
	// 标签在注册时固定，避免每次调用直方图都分配可变参数切片。
	labels := []string{httpGroup(path)}
	next := xerr.WithAPIErrorMetrics(h)
	return r.Router.Handle(method, path, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, req)
		observe(start, labels)
	}))
}

func httpGroup(path string) string {
	switch {
	case strings.HasPrefix(path, "/v1/sys/tenant/"):
		return "http_tenant"
	case path == "/v1/sys/file/upload" || path == "/v1/sys/file/upload-multipart":
		return "http_upload"
	case strings.HasPrefix(path, "/v1/app/"):
		return "http_app"
	case strings.HasPrefix(path, "/v1/sys/ai/"), strings.Contains(path, "stream"), strings.Contains(path, "download"):
		return "http_other"
	default:
		return "http_default"
	}
}

// InstrumentRPC 在 zrpc 内置拦截链外计时，超时返回后不再等待迟到的业务结果。
func InstrumentRPC(server *zrpc.RpcServer, enabled bool) {
	if enabled && prometheus.Enabled() {
		server.AddOptions(grpc.ChainUnaryInterceptor(unaryLatency))
	}
}

var rpcLabels = []string{"rpc"}

func unaryLatency(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	start := time.Now()
	resp, err := handler(ctx, req)
	observe(start, rpcLabels)
	return resp, err
}

func observe(start time.Time, labels []string) {
	duration.ObserveFloat(float64(time.Since(start))/float64(time.Millisecond), labels...)
}
