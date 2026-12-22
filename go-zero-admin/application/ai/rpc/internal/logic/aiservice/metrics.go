package aiservicelogic

import (
	"time"

	"github.com/zeromicro/go-zero/core/metric"
	"go-zero-admin/application/ai/rpc/internal/model"
)

// 只使用固定枚举。用户、应用、请求号、问题和上游原文均不进入指标。
var (
	aiDuration = metric.NewHistogramVec(&metric.HistogramVecOpts{
		Namespace: "gozero_admin", Name: "ai_duration_ms", Help: "AI RPC time to first content or completion in milliseconds.",
		Labels: []string{"phase"}, Buckets: []float64{50, 100, 250, 500, 1000, 2000, 3000, 5000, 10000, 15000, 30000, 45000, 60000, 90000, 120000},
	})
	aiInflight = metric.NewGaugeVec(&metric.GaugeVecOpts{Namespace: "gozero_admin", Name: "ai_inflight", Help: "Number of active AI calls."})
	aiCalls    = metric.NewCounterVec(&metric.CounterVecOpts{Namespace: "gozero_admin", Name: "ai_calls_total", Help: "AI calls by business outcome.", Labels: []string{"status"}})
	aiTokens   = metric.NewCounterVec(&metric.CounterVecOpts{Namespace: "gozero_admin", Name: "ai_tokens_total", Help: "Known AI token usage reported by providers."})
)

func recordCall(start time.Time, call model.AiCall, saved bool) {
	aiInflight.Dec()
	aiDuration.Observe(time.Since(start).Milliseconds(), "complete")
	if !saved {
		call.Status = "unknown"
	}
	aiCalls.Inc(call.Status)
	if call.Tokens.Valid && call.Tokens.Int64 >= 0 {
		aiTokens.Add(float64(call.Tokens.Int64))
	}
}
