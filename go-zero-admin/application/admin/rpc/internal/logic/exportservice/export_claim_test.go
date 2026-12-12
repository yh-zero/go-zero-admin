package exportservicelogic

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 在隔离库中用同一事务观察领取、过期、重领及迟到的写入，退出时回滚。
func TestExportClaimRecovery(t *testing.T) {
	dsn := os.Getenv("GOZERO_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rollback := errors.New("回滚领取夹具")
	err = sqlx.NewSqlConnFromDB(db).TransactCtx(t.Context(), func(ctx context.Context, s sqlx.Session) error {
		tasks := model.NewExportTaskModel(sqlx.NewSqlConnFromSession(s), 0)
		if next, err := tasks.Next(ctx); err != nil || next != nil {
			t.Fatalf("需要空闲导出队列: %v", err)
		}
		actor := &adminpb.Actor{UserId: 1}
		if _, err := tasks.Create(ctx, actor, "audit", "null"); err == nil {
			t.Fatal("RPC 必须拒绝非对象参数")
		}
		id, err := tasks.Create(ctx, actor, "audit", "{}")
		if err != nil {
			return err
		}
		checkNext := func(want bool) {
			t.Helper()
			row, err := tasks.Next(ctx)
			if err != nil || (row != nil) != want || row != nil && row.Id != id {
				t.Fatalf("领取候选不符: %v", err)
			}
		}
		checkClaim := func(token string, want bool) {
			t.Helper()
			if ok, err := tasks.Claim(ctx, id, token); ok != want || err != nil {
				t.Fatalf("领取结果 %v: %v", ok, err)
			}
		}
		checkNext(true)
		workerCtx, stop := context.WithCancel(ctx)
		defer stop()
		n := &notices{}
		audit := auditPages{walk: func(ctx context.Context) error {
			stop()
			return ctx.Err()
		}}
		logic := NewCreateExportTaskLogic(workerCtx, &svc.ServiceContext{ExportTaskModel: tasks, NotificationModel: n, SysAuditLogModel: audit})
		if !logic.runNext() || workerCtx.Err() == nil || len(n.levels) != 0 {
			t.Fatal("停机取消应归还任务且不通知")
		}
		pending, err := tasks.FindOwned(ctx, actor, id, true)
		if err != nil || pending.Status != "pending" || pending.StartedAt != 0 || pending.CompletedAt != 0 || pending.Error != "" {
			t.Fatalf("停机归还状态异常: %v", err)
		}
		var cleared int
		if err := s.QueryRowCtx(ctx, &cleared, "SELECT COUNT(*) FROM sys_export_task WHERE id=? AND claim_token=''", id); err != nil || cleared != 1 {
			t.Fatalf("归还未清空领取令牌: %v", err)
		}
		checkNext(true)
		checkClaim("first", true)
		checkNext(false)
		checkClaim("second", false)
		if _, err = s.ExecCtx(ctx, "UPDATE sys_export_task SET started_at=NOW()-INTERVAL 11 MINUTE WHERE id=?", id); err != nil {
			return err
		}
		checkNext(true)
		checkClaim("second", true)
		if err := tasks.Release(ctx, id, "first"); !errors.Is(err, model.ErrExportClaimLost) {
			t.Fatalf("旧执行者归还: %v", err)
		}
		if err := tasks.Complete(ctx, id, "first", "late.csv", "late", 1); !errors.Is(err, model.ErrExportClaimLost) {
			t.Fatalf("旧执行者完成: %v", err)
		}
		if err := tasks.Fail(ctx, id, "first", "late"); !errors.Is(err, model.ErrExportClaimLost) {
			t.Fatalf("旧执行者失败: %v", err)
		}
		if err := tasks.Complete(ctx, id, "second", "ok.csv", "ok", 1); err != nil {
			return err
		}
		if err := tasks.Release(ctx, id, "second"); !errors.Is(err, model.ErrExportClaimLost) {
			t.Fatalf("完成后迟到归还: %v", err)
		}
		if err := tasks.Fail(ctx, id, "second", "late"); !errors.Is(err, model.ErrExportClaimLost) {
			t.Fatalf("迟到失败: %v", err)
		}
		row, err := tasks.FindOwned(ctx, actor, id, true)
		if err != nil || row.Status != "succeeded" || row.ResultContent != "ok" {
			t.Fatalf("终态不符: %v", err)
		}
		checkNext(false)
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
