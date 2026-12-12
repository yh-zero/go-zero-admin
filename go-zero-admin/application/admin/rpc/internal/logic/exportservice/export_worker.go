package exportservicelogic

import (
	"context"
	"errors"
	"fmt"
	"time"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"

	"github.com/google/uuid"
)

func (l *CreateExportTaskLogic) runNext() bool {
	ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
	defer cancel()
	tasks := l.svcCtx.ExportTaskModel
	task, err := tasks.Next(ctx)
	if err != nil {
		l.Errorf("读取导出队列失败: %T", err)
		return false
	}
	if task == nil {
		return false
	}
	token := uuid.NewString()
	claimed, err := tasks.Claim(ctx, task.Id, token)
	if err != nil {
		if l.ctx.Err() == context.Canceled {
			// 领取可能已提交，按本次令牌归还。
			l.releaseExportTask(task.Id, token)
			return false
		}
		l.Errorf("领取导出任务 %d 失败: %T", task.Id, err)
		return false
	}
	cancel()
	if claimed {
		l.runExportTask(task, token)
	}
	return true
}

func (l *CreateExportTaskLogic) releaseExportTask(id int64, token string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
	defer cancel()
	if err := l.svcCtx.ExportTaskModel.Release(ctx, id, token); err != nil && !errors.Is(err, model.ErrExportClaimLost) {
		l.Errorf("归还导出任务 %d 失败，等待过期重领: %T", id, err)
	}
}

func (l *CreateExportTaskLogic) runExportTask(task *model.ExportTaskRow, token string) {
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Minute)
	defer cancel()
	name, content, total, err := l.generateExport(ctx, task)
	if ctxErr := ctx.Err(); ctxErr != nil {
		// 主动取消来自工作池停机，生成超时仍须写入失败终态。
		if ctxErr == context.Canceled {
			l.releaseExportTask(task.Id, token)
			return
		}
		err = ctxErr
	}
	cancel()

	// 生成超时不能阻止终态写入。完成结果未知时，后续归还或失败写入均受原领取令牌保护。
	detached := context.WithoutCancel(l.ctx)
	if err == nil {
		completeCtx, done := context.WithTimeout(detached, 10*time.Second)
		err = l.svcCtx.ExportTaskModel.Complete(completeCtx, task.Id, token, name, content, total)
		done()
		if errors.Is(err, model.ErrExportClaimLost) {
			return
		}
		if err != nil && l.ctx.Err() == context.Canceled {
			// 完成若已提交，归还条件不再成立。
			l.releaseExportTask(task.Id, token)
			return
		}
	}
	message := ""
	if err != nil {
		message = "导出失败，请稍后重试"
		switch {
		case errors.Is(err, errExportRows), errors.Is(err, errExportBytes), errors.Is(err, errExportParams):
			message = err.Error()
		case errors.Is(err, context.DeadlineExceeded):
			message = "导出超时，请缩小筛选范围"
		case errors.Is(err, model.ErrDataScopeDenied):
			message = "无权导出所选用户"
		default:
			l.Errorf("导出任务 %d 失败: %T", task.Id, err)
		}
		failCtx, done := context.WithTimeout(detached, 5*time.Second)
		updateErr := l.svcCtx.ExportTaskModel.Fail(failCtx, task.Id, token, message)
		done()
		if updateErr != nil {
			l.Errorf("导出任务 %d 失败状态未写入: %T", task.Id, updateErr)
			return
		}
	}
	notifyCtx, done := context.WithTimeout(detached, 3*time.Second)
	defer done()
	l.notifyExportResult(notifyCtx, task, err == nil, message)
}

func (l *CreateExportTaskLogic) generateExport(ctx context.Context, task *model.ExportTaskRow) (name, content string, total int64, err error) {
	// 同一份数据可能反复触发异常，交由当前领取者写入失败终态，避免无限过期重领。
	defer func() {
		if cause := recover(); cause != nil {
			l.Errorf("生成导出任务 %d 异常中断: %T", task.Id, cause)
			err = errors.New("导出生成异常")
		}
	}()
	switch task.Type {
	case "users":
		return l.exportUsers(ctx, task)
	case "audit":
		return l.exportAudit(ctx, task)
	default:
		return "", "", 0, errExportParams
	}
}

func (l *CreateExportTaskLogic) notifyExportResult(ctx context.Context, task *model.ExportTaskRow, success bool, message string) {
	level, title, content := "success", "导出完成", fmt.Sprintf("%s 导出任务 #%d 已完成，请前往通知中心的导出任务页签下载。", exportTypeName(task.Type), task.Id)
	if !success {
		level, title, content = "error", "导出失败", fmt.Sprintf("%s 导出任务 #%d 失败：%s", exportTypeName(task.Type), task.Id, message)
	}
	if _, err := l.svcCtx.NotificationModel.Create(ctx, &adminpb.Actor{}, &model.NotificationRow{Title: title, Content: content, Level: level, Link: "/sys/notifications?tab=exports", AudienceType: "USER", AudienceId: task.CreatedBy}); err != nil {
		l.Errorf("导出通知失败: %T", err)
	}
}

func exportTypeName(taskType string) string {
	if taskType == "audit" {
		return "审计日志"
	}
	return "用户"
}

func mapExportTask(row *model.ExportTaskRow) *adminpb.ExportTaskInfo {
	return &adminpb.ExportTaskInfo{Id: row.Id, Type: row.Type, Status: row.Status, Params: row.Params, ResultName: row.ResultName, TotalRows: row.TotalRows, Error: row.Error, CreatedAt: row.CreatedAt, StartedAt: row.StartedAt, CompletedAt: row.CompletedAt}
}
