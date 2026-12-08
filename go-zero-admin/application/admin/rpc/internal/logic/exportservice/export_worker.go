package exportservicelogic

import (
	"context"
	"fmt"
	"time"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
)

func (l *CreateExportTaskLogic) runExportTask(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	claimed, err := l.svcCtx.ExportTaskModel.Claim(ctx, id)
	if err != nil || !claimed {
		if err != nil {
			l.Errorf("claim export task failed: %v", err)
		}
		return
	}
	task, err := l.svcCtx.ExportTaskModel.FindForWorker(ctx, id)
	if err != nil {
		l.Errorf("load export task failed: %v", err)
		return
	}
	name, content, total, err := l.generateExport(ctx, task)
	if err != nil {
		if updateErr := l.svcCtx.ExportTaskModel.Fail(ctx, id, err.Error()); updateErr != nil {
			l.Errorf("fail export task failed: %v", updateErr)
			return
		}
		l.notifyExportResult(ctx, task, false, err.Error())
		return
	}
	if err := l.svcCtx.ExportTaskModel.Complete(ctx, id, name, content, total); err != nil {
		l.Errorf("complete export task failed: %v", err)
		return
	}
	l.notifyExportResult(ctx, task, true, "")
}

func (l *CreateExportTaskLogic) generateExport(ctx context.Context, task *model.ExportTaskRow) (string, string, int64, error) {
	switch task.Type {
	case "users":
		return l.exportUsers(ctx, task)
	case "audit":
		return l.exportAudit(ctx, task)
	default:
		return "", "", 0, fmt.Errorf("不支持的导出类型")
	}
}

func (l *CreateExportTaskLogic) notifyExportResult(ctx context.Context, task *model.ExportTaskRow, success bool, message string) {
	level, title, content := "success", "导出完成", fmt.Sprintf("%s 导出任务 #%d 已完成，请前往导出中心下载。", exportTypeName(task.Type), task.Id)
	if !success {
		level, title, content = "error", "导出失败", fmt.Sprintf("%s 导出任务 #%d 失败：%s", exportTypeName(task.Type), task.Id, message)
	}
	if _, err := l.svcCtx.NotificationModel.Create(ctx, &adminpb.Actor{}, &model.NotificationRow{Title: title, Content: content, Level: level, Link: "/sys/notifications?tab=exports", AudienceType: "USER", AudienceId: task.CreatedBy}); err != nil {
		l.Errorf("export notification failed: %v", err)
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
