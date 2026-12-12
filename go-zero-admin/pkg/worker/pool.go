// Package worker 为持久任务提供有界轮询。领取、并发冲突与终态由各业务模型负责。
package worker

import (
	"context"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

type Pool struct {
	cancel context.CancelFunc
	wake   chan struct{}
	wg     sync.WaitGroup
}

// Start 立即检查队列。run 每次只处理有界工作，返回 true 表示可以继续领取。
func Start(parent context.Context, slots int, interval time.Duration, run func(context.Context) bool) *Pool {
	return StartBackoff(parent, slots, interval, interval, run)
}

// StartBackoff 在队列空闲时逐步放慢轮询，收到本地通知或领取成功后恢复初始间隔。
func StartBackoff(parent context.Context, slots int, initial, maximum time.Duration, run func(context.Context) bool) *Pool {
	if slots < 1 || initial <= 0 || maximum < initial || run == nil {
		panic("后台任务并发数、轮询间隔与处理函数必须有效")
	}
	ctx, cancel := context.WithCancel(parent)
	p := &Pool{cancel: cancel, wake: make(chan struct{}, slots)}
	for range slots {
		p.wg.Go(func() {
			interval := initial
			timer := time.NewTimer(interval)
			defer timer.Stop()
			for ctx.Err() == nil {
				if attempt(ctx, run) {
					interval = initial
					continue
				}
				timer.Reset(interval)
				select {
				case <-ctx.Done():
					return
				case <-p.wake:
					interval = initial
				case <-timer.C:
					interval += min(interval, maximum-interval)
				}
			}
		})
	}
	return p
}

func attempt(ctx context.Context, run func(context.Context) bool) (more bool) {
	defer func() {
		if recover() != nil {
			logx.WithContext(ctx).Error("后台任务异常中断，等待下轮核对")
		}
	}()
	return run(ctx)
}

// Wake 合并高频通知，跨实例通知遗漏时仍有定期检查。
func (p *Pool) Wake() {
	for range cap(p.wake) {
		select {
		case p.wake <- struct{}{}:
		default:
			return
		}
	}
}

// Stop 取消在途任务并等待各执行槽退出，可重复调用。
func (p *Pool) Stop() { p.cancel(); p.wg.Wait() }
