package xerr

import (
	"strconv"

	"github.com/zeromicro/go-zero/core/metric"
)

// 业务失败指标：按业务码与来源计数，供 Prometheus 计算业务失败率。
// go-zero 的 metric 在包初始化时注册，Inc 时才检查 Prometheus 是否启用，
// 因此未启用时既不 panic 也不产生开销。
var apiErrorTotal = metric.NewCounterVec(&metric.CounterVecOpts{
	Namespace: "gozero_admin",
	Subsystem: "api",
	Name:      "errors_total",
	Help:      "api business error count by business code and source.",
	Labels:    []string{"code", "source"},
})

// observeAPIError 记录一次失败响应；source 区分进程内业务错误、RPC 业务错误、RPC 传输错误与框架错误。
func observeAPIError(code uint32, source string) {
	apiErrorTotal.Inc(strconv.FormatUint(uint64(code), 10), source)
}
