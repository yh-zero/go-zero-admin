package exportservicelogic

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/exportcsv"
)

type auditPages struct {
	model.SysAuditLogModel
	rows  int64
	width int
	walk  func(context.Context) error
}

func (p auditPages) WalkExportAudit(ctx context.Context, _ model.AuditLogListFilter, visit func(*model.AuditLogRow) error) error {
	if p.walk != nil {
		return p.walk(ctx)
	}
	for i := p.rows; i > 0; i-- {
		if err := visit(&model.AuditLogRow{Id: i, UserAgent: strings.Repeat("界", p.width), ErrorMsg: strings.Repeat("错", p.width)}); err != nil {
			return err
		}
	}
	return nil
}

type taskQueue struct {
	model.ExportTaskModel
	pending              int64
	completeErr, failErr error
	completed            int
	failed               string
}

func (q *taskQueue) Next(context.Context) (*model.ExportTaskRow, error) {
	if q.pending == 0 {
		return nil, nil
	}
	return &model.ExportTaskRow{Type: "audit", Id: q.pending}, nil
}

func (q *taskQueue) Claim(_ context.Context, id int64, token string) (bool, error) {
	if id != q.pending || token == "" {
		return false, errors.New("领取无效")
	}
	q.pending--
	return true, nil
}

func (q *taskQueue) Complete(ctx context.Context, _ int64, _, _, _ string, _ int64) error {
	q.completed++
	return q.completeErr
}

func (q *taskQueue) Fail(ctx context.Context, _ int64, _, msg string) error {
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
		return errors.New("收尾上下文不可用")
	}
	q.failed = msg
	return q.failErr
}

type stoppingQueue struct {
	taskQueue
	next                        sync.Once
	token                       string
	released                    int
	releaseErr                  error
	stopOnClaim, stopOnComplete context.CancelFunc
}

func (q *stoppingQueue) Next(ctx context.Context) (row *model.ExportTaskRow, err error) {
	q.next.Do(func() { row, err = q.taskQueue.Next(ctx) })
	return
}

func (q *stoppingQueue) Claim(ctx context.Context, id int64, token string) (bool, error) {
	q.token = token
	if q.stopOnClaim != nil {
		q.stopOnClaim()
		return false, ctx.Err()
	}
	return q.taskQueue.Claim(ctx, id, token)
}

func (q *stoppingQueue) Complete(ctx context.Context, id int64, token, name, content string, total int64) error {
	if q.stopOnComplete != nil {
		q.stopOnComplete()
	}
	return q.taskQueue.Complete(ctx, id, token, name, content, total)
}

func (q *stoppingQueue) Release(ctx context.Context, id int64, token string) error {
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || id != 1 || token == "" || token != q.token {
		return errors.New("归还上下文或领取信息无效")
	}
	q.released++
	return q.releaseErr
}

func TestExportWorkerStop(t *testing.T) {
	for _, releaseErr := range []error{nil, model.ErrExportClaimLost, context.DeadlineExceeded} {
		q := &stoppingQueue{taskQueue: taskQueue{pending: 1}, releaseErr: releaseErr}
		n := &notices{}
		started := make(chan struct{})
		audit := auditPages{walk: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}}
		pool := StartWorker(t.Context(), &svc.ServiceContext{ExportTaskModel: q, NotificationModel: n, SysAuditLogModel: audit})
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			pool.Stop()
			t.Fatal("导出未启动")
		}
		pool.Stop()
		if q.released != 1 || q.completed != 0 || q.failed != "" || len(n.levels) != 0 {
			t.Fatalf("停机应仅尝试归还一次，归还结果 %v", releaseErr)
		}
	}
}

func TestExportStopDuringWrite(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		duringClaim              bool
		completeErr              error
		wantRelease, wantSuccess int
	}{
		{"领取结果未知", true, nil, 1, 0},
		{"完成结果未知", false, context.DeadlineExceeded, 1, 0},
		{"已完成", false, nil, 0, 1},
		{"已被接管", false, model.ErrExportClaimLost, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q := &stoppingQueue{taskQueue: taskQueue{pending: 1, completeErr: tc.completeErr}}
			if tc.duringClaim {
				q.stopOnClaim = cancel
			} else {
				q.stopOnComplete = cancel
			}
			n := &notices{}
			logic := NewCreateExportTaskLogic(ctx, &svc.ServiceContext{ExportTaskModel: q, NotificationModel: n, SysAuditLogModel: auditPages{}})
			logic.runNext()
			if ctx.Err() == nil || q.released != tc.wantRelease || q.failed != "" || len(n.levels) != tc.wantSuccess || tc.wantSuccess == 1 && n.levels[0] != "success" {
				t.Fatalf("归还 %d 次，失败 %q，通知 %v", q.released, q.failed, n.levels)
			}
		})
	}
}

type notices struct {
	model.NotificationModel
	levels []string
}

func (n *notices) Create(_ context.Context, _ *adminpb.Actor, row *model.NotificationRow) (int64, error) {
	n.levels = append(n.levels, row.Level)
	return 1, nil
}

func TestExportWorkerDrain(t *testing.T) {
	q, n := &taskQueue{pending: 105}, &notices{}
	logic := NewCreateExportTaskLogic(t.Context(), &svc.ServiceContext{ExportTaskModel: q, NotificationModel: n, SysAuditLogModel: auditPages{}})
	for i := 0; i < 105; i++ {
		if !logic.runNext() {
			t.Fatalf("仅消费 %d 条", i)
		}
	}
	if logic.runNext() || q.completed != 105 || len(n.levels) != 105 || n.levels[104] != "success" {
		t.Fatal("未完整处理积压任务")
	}
}

func TestExportGenerationPanic(t *testing.T) {
	q, n := &taskQueue{pending: 2}, &notices{}
	service := &svc.ServiceContext{ExportTaskModel: q, NotificationModel: n, SysAuditLogModel: auditPages{
		walk: func(context.Context) error { panic("private detail") },
	}}
	logic := NewCreateExportTaskLogic(t.Context(), service)
	if !logic.runNext() || q.failed != "导出失败，请稍后重试" || q.completed != 0 || len(n.levels) != 1 || n.levels[0] != "error" {
		t.Fatal("生成异常应安全结束当前任务并通知失败")
	}
	service.SysAuditLogModel = auditPages{}
	if !logic.runNext() || q.completed != 1 || len(n.levels) != 2 || n.levels[1] != "success" {
		t.Fatal("生成异常不应阻塞后续任务")
	}
}

func TestExportTerminalWrite(t *testing.T) {
	dbErr := errors.New("private detail")
	for _, tc := range []struct {
		name                 string
		expired              bool
		completeErr, failErr error
		wantFail, notify     bool
	}{
		{"生成超时", true, nil, nil, true, true},
		{"完成写入失败", false, dbErr, nil, true, true},
		{"完成写入结果未知且失去领取权", false, dbErr, model.ErrExportClaimLost, true, false},
		{"已被接管", false, model.ErrExportClaimLost, nil, false, false},
		{"两次写入均失败", false, dbErr, dbErr, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, n := &taskQueue{completeErr: tc.completeErr, failErr: tc.failErr}, &notices{}
			ctx := t.Context()
			if tc.expired {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			}
			logic := NewCreateExportTaskLogic(ctx, &svc.ServiceContext{ExportTaskModel: q, NotificationModel: n, SysAuditLogModel: auditPages{}})
			logic.runExportTask(&model.ExportTaskRow{Type: "audit", Id: 1}, "token")
			if (q.failed != "") != tc.wantFail || strings.Contains(q.failed, dbErr.Error()) || tc.expired && q.completed != 0 {
				t.Fatalf("终态异常 %q", q.failed)
			}
			if (len(n.levels) > 0) != tc.notify || len(n.levels) > 1 || tc.notify && n.levels[0] != "error" {
				t.Fatalf("通知异常 %v", n.levels)
			}
		})
	}
}

type auditDepartmentRows struct{ model.SysAuditLogModel }

func (auditDepartmentRows) WalkExportAudit(_ context.Context, _ model.AuditLogListFilter, visit func(*model.AuditLogRow) error) error {
	for _, dept := range []sql.NullInt64{{Int64: 42, Valid: true}, {Valid: true}, {}} {
		if err := visit(&model.AuditLogRow{DeptId: dept}); err != nil {
			return err
		}
	}
	return nil
}

func TestExportAuditDepartment(t *testing.T) {
	logic := NewCreateExportTaskLogic(t.Context(), &svc.ServiceContext{SysAuditLogModel: auditDepartmentRows{}})
	_, content, n, err := logic.exportAudit(t.Context(), &model.ExportTaskRow{})
	if err != nil || n != 3 {
		t.Fatalf("导出异常: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(content, "\uFEFF"))).ReadAll()
	if err != nil || len(rows) != 4 || len(rows[0]) != 14 || rows[0][12] != "created_at" {
		t.Fatalf("导出 CSV 结构异常: %v", err)
	}
	for i, want := range []string{"dept_id", "42", "0", ""} {
		if rows[i][13] != want {
			t.Fatalf("任务 CSV 第 %d 行部门不符", i)
		}
	}
}

func TestExportCSVByteBoundary(t *testing.T) {
	// BOM、列名、换行和中文字符都占字节，最后一次 Flush 也可能使文件越界。
	const prefix = "\uFEFFname\n"
	value := strings.Repeat("界", (exportcsv.MaxTaskBytes-len(prefix)-1)/3)
	value += strings.Repeat("x", exportcsv.MaxTaskBytes-len(prefix)-len(value)-1)
	generate := func(value string) (string, string, int64, error) {
		return generateCSV(t.Context(), "ok.csv", []string{"name"},
			func(visit func(*string) error) error { return visit(&value) },
			func(row *string) []string { return []string{*row} })
	}
	if _, content, count, err := generate(value); err != nil || count != 1 || len(content) != exportcsv.MaxTaskBytes {
		t.Fatalf("恰好达到字节上限的 CSV 应成功，实际 %d 字节，错误 %v", len(content), err)
	}
	if name, content, count, err := generate(value + "x"); !errors.Is(err, exportcsv.ErrTooManyBytes) || name != "" || content != "" || count != 0 {
		t.Fatal("超出一字节时不能返回成功结果或截断文件")
	}
}

func TestExportAuditCSVSize(t *testing.T) {
	service := &svc.ServiceContext{SysAuditLogModel: auditPages{rows: 10000, width: 100}}
	logic := NewCreateExportTaskLogic(t.Context(), service)
	_, csv, total, err := logic.exportAudit(t.Context(), &model.ExportTaskRow{})
	if err != nil || total != 10000 || len(csv) <= 4<<20 || len(csv) > exportcsv.MaxTaskBytes || strings.Count(csv, "\n") != 10001 {
		t.Fatalf("10000 行 CSV 异常: %d %v", len(csv), err)
	}
	q, n := &taskQueue{}, &notices{}
	service.SysAuditLogModel = auditPages{rows: 10000, width: 512}
	service.ExportTaskModel = q
	service.NotificationModel = n
	logic.runExportTask(&model.ExportTaskRow{Type: "audit", Id: 1}, "token")
	if q.completed != 0 || q.failed != exportcsv.ErrTooManyBytes.Error() || len(n.levels) != 1 || n.levels[0] != "error" {
		t.Fatal("超出 MEDIUMTEXT 上限的任务应直接失败")
	}
}
