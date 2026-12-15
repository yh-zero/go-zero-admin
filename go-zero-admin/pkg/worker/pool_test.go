package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestBackoffIdleAndWake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		p := StartBackoff(t.Context(), 1, 15*time.Second, time.Minute, func(context.Context) bool {
			calls.Add(1)
			return false
		})
		defer p.Stop()
		expect := func(n int32) {
			t.Helper()
			synctest.Wait()
			if got := calls.Load(); got != n {
				t.Fatalf("轮询 %d 次，预期 %d 次", got, n)
			}
		}
		expect(1)
		time.Sleep(44 * time.Second)
		expect(2)
		time.Sleep(time.Second)
		expect(3)
		time.Sleep(2 * time.Minute)
		expect(5)
		p.Wake()
		expect(6)
		time.Sleep(15 * time.Second)
		expect(7)
	})
}

func TestPoolWakeLimitAndStop(t *testing.T) {
	entered := make(chan struct{}, 4)
	var calls atomic.Int32
	p := Start(t.Context(), 2, time.Hour, func(ctx context.Context) bool {
		n := calls.Add(1)
		entered <- struct{}{}
		if n > 2 {
			<-ctx.Done()
		}
		return false
	})
	defer p.Stop()
	wait := func() {
		t.Helper()
		for range 2 {
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("未收到两个执行槽的响应")
			}
		}
	}
	wait()
	for range 100 {
		p.Wake()
	}
	wait()
	p.Stop()
	if calls.Load() != 4 {
		t.Fatalf("执行槽或停止异常: %d", calls.Load())
	}
}

func TestPoolContinuesAndRecovers(t *testing.T) {
	var calls atomic.Int32
	done := make(chan struct{})
	p := Start(t.Context(), 1, 20*time.Millisecond, func(ctx context.Context) bool {
		switch calls.Add(1) {
		case 1:
			panic("isolated")
		case 2:
			return true
		case 3:
			close(done)
		}
		return false
	})
	defer p.Stop()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("异常后未恢复轮询")
	}
}
