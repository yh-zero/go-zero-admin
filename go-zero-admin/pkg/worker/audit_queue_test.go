package worker

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

var testAuditMetrics = NewAuditMetrics("worker_test")

func TestAuditQueueDeliveryFailureDoesNotReplayOrStop(t *testing.T) {
	var seen []int
	queue := NewAuditQueue(testAuditMetrics, 1, func(_ context.Context, n int) error {
		seen = append(seen, n)
		switch n {
		case 1:
			return errors.New("提交结果未知")
		case 2:
			panic("写入异常")
		}
		return nil
	})
	for n := 1; n <= 3; n++ {
		if !queue.Submit(n) {
			t.Error("队列不应拒绝提交")
		}
	}
	queue.Stop()
	if !slices.Equal(seen, []int{1, 2, 3}) {
		t.Fatalf("投递失败影响了后续记录或重复写入 %v", seen)
	}
}

func TestAuditQueueShutdownDuringSubmit(t *testing.T) {
	var accepted, written atomic.Int64
	queue := NewAuditQueue(testAuditMetrics, 2, func(_ context.Context, _ int) error { written.Add(1); return nil })
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for range 8 {
		wg.Go(func() {
			<-gate
			for n := range 128 {
				if queue.Submit(n) {
					accepted.Add(1)
				}
			}
		})
	}
	if queue.Submit(1) {
		accepted.Add(1)
	}
	close(gate)
	queue.Stop()
	wg.Wait()
	if queue.Submit(2) || written.Load() != accepted.Load() {
		t.Fatal("关停时已接收的记录未排空或仍在接收迟到记录")
	}
}
