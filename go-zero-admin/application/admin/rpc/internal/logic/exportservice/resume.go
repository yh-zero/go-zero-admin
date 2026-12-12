package exportservicelogic

import (
	"context"
	"time"

	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/worker"
)

// StartWorker 持续消费数据库队列。唤醒只缩短等待时间，重启或漏掉信号也能继续领取。
func StartWorker(ctx context.Context, svcCtx *svc.ServiceContext) *worker.Pool {
	return worker.Start(ctx, 2, 15*time.Second, func(ctx context.Context) bool {
		return NewCreateExportTaskLogic(ctx, svcCtx).runNext()
	})
}
