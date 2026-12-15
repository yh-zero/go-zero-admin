package exportservicelogic

import (
	"context"
	"time"

	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/worker"
)

// 创建任务会主动唤醒工作池。长期空闲时降低两个执行槽的探测频率，漏掉唤醒仍能在一分钟内发现任务。
func StartWorker(ctx context.Context, svcCtx *svc.ServiceContext) *worker.Pool {
	return worker.StartBackoff(ctx, 2, 15*time.Second, time.Minute, func(ctx context.Context) bool {
		return NewCreateExportTaskLogic(ctx, svcCtx).runNext()
	})
}
