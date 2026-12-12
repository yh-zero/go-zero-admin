package svc

import (
	"context"
	"errors"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/pkg/worker"
)

// StartWorkflowRecovery 只注入过期状态写入能力，恢复过程不持有工具或模型客户端。
func (s *ServiceContext) StartWorkflowRecovery(parent context.Context) func() {
	failBatch := s.AiTaskModel.FailStaleBatch
	pool := worker.Start(parent, 1, 15*time.Second, func(parent context.Context) bool {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		more, err := failBatch(ctx)
		if errors.Is(err, model.ErrTaskCommitted) {
			logx.WithContext(ctx).Error("过期工作流已收尾，缓存失效未确认")
		} else if err != nil && parent.Err() == nil {
			logx.WithContext(ctx).Error("过期工作流状态更新失败，等待下一轮")
		}
		return err == nil && more
	})
	return pool.Stop
}
