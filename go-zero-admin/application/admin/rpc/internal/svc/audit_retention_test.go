package svc

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"go-zero-admin/application/admin/rpc/internal/model"
)

type retentionAudit struct {
	model.SysAuditLogModel
	calls int
}

func TestAuditRetentionProtectsSecurityWindow(t *testing.T) {
	for _, tc := range []struct {
		days, lookback int
		wantError      bool
	}{
		{0, 30, false}, {7, 30, true}, {30, 30, false}, {30, 90, true},
		{6, 0, true}, {7, 0, false}, {7, 3, false},
	} {
		s := &ServiceContext{SysAuditLogModel: new(retentionAudit)}
		s.Config.Audit.RetentionDays = tc.days
		s.Config.Audit.CleanupIntervalSeconds = 60
		s.Config.Audit.CleanupBatchSize = 1
		s.Config.Security.AbnormalLoginLookbackDays = tc.lookback
		stop, err := s.StartRetentionWorkers(t.Context())
		if stop != nil {
			stop()
		}
		if (err != nil) != tc.wantError {
			t.Errorf("保留 %d 天、回溯 %d 天，校验结果不符：%v", tc.days, tc.lookback, err)
		}
	}
}

func (a *retentionAudit) PurgeBefore(ctx context.Context, cutoff int64, batch int) (int64, error) {
	a.calls++
	if a.calls == 1 {
		return int64(batch), nil
	}
	return 1, nil
}

type retentionExports struct {
	model.ExportTaskModel
	calls int
}

func (e *retentionExports) PurgeExpired(ctx context.Context, batch int) (int64, error) {
	e.calls++
	if e.calls == 1 {
		return int64(batch), nil
	}
	return 0, context.DeadlineExceeded
}

type retentionNotifications struct {
	model.NotificationModel
	calls int
}

func (n *retentionNotifications) PurgeInactive(ctx context.Context, days, batch int) (int64, error) {
	n.calls++
	if n.calls == 1 {
		return int64(batch), nil
	}
	return 0, nil
}

func TestRetentionWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, e, n := new(retentionAudit), new(retentionExports), new(retentionNotifications)
		s := &ServiceContext{SysAuditLogModel: a, ExportTaskModel: e, NotificationModel: n}
		check := func(calls int) {
			t.Helper()
			synctest.Wait()
			if a.calls != calls || e.calls != calls || n.calls != calls {
				t.Fatalf("预期各执行 %d 次，实际审计 %d，导出 %d，通知 %d", calls, a.calls, e.calls, n.calls)
			}
		}
		stop, err := s.StartRetentionWorkers(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		check(0)
		stop()
		s.Config.Audit.RetentionDays = 30
		s.Config.Audit.CleanupIntervalSeconds = 3600
		s.Config.Audit.CleanupBatchSize = 1000
		s.Config.Export.RetentionDays = 7
		s.Config.Export.CleanupIntervalSeconds = 3600
		s.Config.Export.CleanupBatchSize = 101
		if _, err := s.StartRetentionWorkers(t.Context()); err == nil {
			t.Fatal("错误配置启动了清理")
		}
		check(0)
		s.Config.Export.CleanupBatchSize = 10
		s.Config.Notification.RetentionDays = 7
		s.Config.Notification.CleanupIntervalSeconds = 3600
		s.Config.Notification.CleanupBatchSize = model.MaxNotificationCleanupBatch + 1
		if _, err := s.StartRetentionWorkers(t.Context()); err == nil {
			t.Fatal("通知批量无效时不得启动任何清理")
		}
		check(0)
		s.Config.Notification.CleanupBatchSize = 100
		s.Config.AiRetention.CleanupIntervalSeconds = 3600
		s.Config.AiRetention.CleanupBatchSize = model.MaxAiCleanupBatch + 1
		s.Config.AiRetention.ContentDays = 7
		if _, err := s.StartRetentionWorkers(t.Context()); err == nil {
			t.Fatal("AI 清理批量无效时不得启动任何清理")
		}
		s.Config.AiRetention.CleanupBatchSize = 10
		s.Config.AiRetention.CallDays = -1
		if _, err := s.StartRetentionWorkers(t.Context()); err == nil {
			t.Fatal("AI 调用保留天数无效时不得启动任何清理")
		}
		check(0)
		s.Config.AiRetention.ContentDays = 0
		s.Config.AiRetention.CallDays = 0
		stop, err = s.StartRetentionWorkers(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		check(1)
		time.Sleep(time.Second)
		check(2)
		time.Sleep(3599 * time.Second)
		check(2)
		time.Sleep(time.Second)
		check(3)
		stop()
		time.Sleep(time.Hour)
		check(3)
	})
}
