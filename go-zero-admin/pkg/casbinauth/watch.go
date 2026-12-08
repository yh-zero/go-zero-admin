package casbinauth

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
)

const PolicySyncChannel = "casbin:policy:changed"

// WatchChanges 由 API 和各 RPC 实例共用。即使订阅断线，定时器仍会独立核对持久版本。
func WatchChanges(client *redis.Client, refresh func(context.Context) error) {
	ctx, cancel := context.WithCancel(context.Background())
	proc.AddWrapUpListener(cancel)
	defer cancel()
	sub := client.Subscribe(ctx, PolicySyncChannel)
	defer func() { _ = sub.Close() }()
	ch := sub.Channel()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ch:
			if !ok {
				ch = nil
				continue
			}
		case <-ticker.C:
			if ch == nil {
				_ = sub.Close()
				sub = client.Subscribe(ctx, PolicySyncChannel)
				ch = sub.Channel()
			}
		}
		refreshCtx, finish := context.WithTimeout(ctx, 10*time.Second)
		err := refresh(refreshCtx)
		finish()
		if err != nil {
			logx.WithContext(ctx).Errorf("核对权限策略版本失败: %v", err)
		}
	}
}
