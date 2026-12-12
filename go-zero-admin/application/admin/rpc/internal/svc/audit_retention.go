package svc

import (
	"context"
	"fmt"
	"time"

	"go-zero-admin/application/admin/rpc/internal/config"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/worker"

	"github.com/zeromicro/go-zero/core/logx"
)

func validateRetention(name string, days, interval, batch, maxBatch int) error {
	if days != 0 && (days < 1 || days > 365000 || interval < 60 || int64(interval) > int64((1<<63-1)/time.Second) || batch < 1 || batch > maxBatch) {
		return fmt.Errorf("%s 保留策略配置无效", name)
	}
	return nil
}

// 启动前先验证两组配置，防止服务启动失败时已有部分数据被删除。
func (s *ServiceContext) StartRetentionWorkers(ctx context.Context) (func(), error) {
	a, e := s.Config.Audit, s.Config.Export
	if err := validateRetention("Audit", a.RetentionDays, a.CleanupIntervalSeconds, a.CleanupBatchSize, 10000); err != nil {
		return nil, err
	}
	minDays := max(s.Config.Security.AbnormalLoginLookbackDays, config.AbnormalLoginSummaryDays)
	if a.RetentionDays > 0 && a.RetentionDays < minDays {
		return nil, fmt.Errorf("Audit.RetentionDays 必须为 0 或至少 %d 天，以覆盖异常登录回溯和提醒窗口", minDays)
	}
	if err := validateRetention("Export", e.RetentionDays, e.CleanupIntervalSeconds, e.CleanupBatchSize, model.MaxExportCleanupBatch); err != nil {
		return nil, err
	}
	var pools []*worker.Pool
	if a.RetentionDays > 0 {
		pools = append(pools, startRetention(ctx, "audit", a.CleanupIntervalSeconds, func(ctx context.Context) (int64, bool, error) {
			// 与登录事件查询同样按 24 小时计算，避免夏令时切换提前清理。
			cutoff := time.Now().Unix() - int64(a.RetentionDays)*86400
			if cutoff <= 0 {
				return 0, false, nil
			}
			n, err := s.SysAuditLogModel.PurgeBefore(ctx, cutoff, a.CleanupBatchSize)
			return n, n == int64(a.CleanupBatchSize), err
		}))
	}
	if e.RetentionDays > 0 {
		pools = append(pools, startRetention(ctx, "export", e.CleanupIntervalSeconds, func(ctx context.Context) (int64, bool, error) {
			n, err := s.ExportTaskModel.PurgeExpired(ctx, e.CleanupBatchSize)
			return n, n == int64(e.CleanupBatchSize), err
		}))
	}
	return func() {
		for _, p := range pools {
			p.Stop()
		}
	}, nil
}

// 每个策略独立串行运行。满批时短暂停顿继续追赶，未满批时才等待完整间隔。
func startRetention(ctx context.Context, name string, interval int, purge func(context.Context) (int64, bool, error)) *worker.Pool {
	return worker.Start(ctx, 1, time.Duration(interval)*time.Second, func(ctx context.Context) bool {
		batchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		n, full, err := purge(batchCtx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				logx.Errorf("%s retention cleanup failed: %T", name, err)
			}
			return false
		}
		if n > 0 || full {
			logx.Infof("%s retention deleted=%d full_batch=%t", name, n, full)
		}
		if !full {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(time.Second):
			return true
		}
	})
}
