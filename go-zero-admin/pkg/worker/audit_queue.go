package worker

import (
	"context"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/metric"
)

const AuditCapacity = 512

type AuditMetrics struct {
	events  metric.CounterVec
	pending metric.GaugeVec
}

// NewAuditMetrics 每种审计来源注册一次，实例之间共享指标。
func NewAuditMetrics(subsystem string) AuditMetrics {
	return AuditMetrics{
		events: metric.NewCounterVec(&metric.CounterVecOpts{
			Namespace: "gozero_admin", Subsystem: subsystem, Name: "audit_events_total",
			Help: "Audit deliveries and drops by outcome.", Labels: []string{"outcome"},
		}),
		pending: metric.NewGaugeVec(&metric.GaugeVecOpts{
			Namespace: "gozero_admin", Subsystem: subsystem, Name: "audit_pending",
			Help: "Queued and in-flight audit records.",
		}),
	}
}

// AuditQueue 只接收有界的事件快照。发送回调须遵守取消信号，不能持有原始请求。
type AuditQueue[T any] struct {
	mu      sync.RWMutex
	stopped bool
	pending chan T
	wg      sync.WaitGroup
	cancel  context.CancelFunc
	metrics AuditMetrics
	failed  *logx.LessLogger
}

func NewAuditQueue[T any](metrics AuditMetrics, workers int, send func(context.Context, T) error) *AuditQueue[T] {
	if workers < 1 || send == nil {
		panic("审计队列需要有效的工作协程和发送函数")
	}
	ctx, cancel := context.WithCancel(context.Background())
	q := &AuditQueue[T]{pending: make(chan T, AuditCapacity), cancel: cancel, metrics: metrics, failed: logx.NewLessLogger(10_000)}
	for range workers {
		q.wg.Go(func() {
			for record := range q.pending {
				q.deliver(ctx, send, record)
			}
		})
	}
	return q
}

func (q *AuditQueue[T]) deliver(ctx context.Context, send func(context.Context, T) error, record T) {
	defer q.metrics.pending.Dec()
	defer func() {
		if recover() != nil {
			q.metrics.events.Inc("panic")
			q.failed.Error("审计发送异常")
		}
	}()
	if ctx.Err() != nil {
		q.metrics.events.Inc("shutdown")
		return
	}
	if err := send(ctx, record); err != nil {
		// 写入结果未知时不自动重放。
		q.metrics.events.Inc("failed")
		q.failed.Error("审计记录未确认写入")
		return
	}
	q.metrics.events.Inc("written")
}

func (q *AuditQueue[T]) Submit(record T) bool {
	q.mu.RLock()
	defer q.mu.RUnlock()
	if q.stopped {
		q.metrics.events.Inc("shutdown")
		return false
	}
	q.metrics.pending.Inc()
	select {
	case q.pending <- record:
		return true
	default:
		// 请求线程不做日志 I/O，队列饱和由丢弃计数告警。
		q.metrics.pending.Dec()
		q.metrics.events.Inc("full")
		return false
	}
}

// Stop 先停止接收，再限时排空。允许与迟到的请求收尾并发。
func (q *AuditQueue[T]) Stop() {
	q.mu.Lock()
	if !q.stopped {
		q.stopped = true
		close(q.pending)
	}
	q.mu.Unlock()
	timer := time.AfterFunc(3*time.Second, q.cancel)
	q.wg.Wait()
	timer.Stop()
	q.cancel()
}
