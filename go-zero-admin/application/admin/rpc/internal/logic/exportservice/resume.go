package exportservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/rpc/internal/svc"
)

// ResumePending 在进程重启后恢复未完成任务，避免任务永久停留。
func ResumePending(svcCtx *svc.ServiceContext) {
	ctx := context.Background()
	if err := svcCtx.ExportTaskModel.RequeueStale(ctx); err != nil {
		logx.WithContext(ctx).Errorf("requeue stale export tasks failed: %v", err)
	}
	ids, err := svcCtx.ExportTaskModel.ListPendingIDs(ctx)
	if err != nil {
		logx.WithContext(ctx).Errorf("list pending export tasks failed: %v", err)
		return
	}
	for _, id := range ids {
		id := id
		go NewCreateExportTaskLogic(ctx, svcCtx).runExportTask(id)
	}
}
