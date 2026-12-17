// Package benchutil 记录串行 HTTP 和隔离存储基准的分位延迟。
package benchutil

import (
	"slices"
	"testing"
	"time"
)

// Measure 先预热一次，把排序与采样缓冲区分配移到计时之外。
func Measure(b *testing.B, run func()) {
	b.Helper()
	run()
	samples := make([]time.Duration, b.N)
	b.ResetTimer()
	for i := range samples {
		start := time.Now()
		run()
		samples[i] = time.Since(start)
	}
	Report(b, samples)
}

// Report 在停止计时后统计每次操作的 P95，包括并发基准各自记录的请求耗时。
func Report(b *testing.B, samples []time.Duration) {
	b.StopTimer()
	slices.Sort(samples)
	b.ReportMetric(float64(samples[(95*len(samples)-1)/100].Nanoseconds())/1000, "us/p95")
}
