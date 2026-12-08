package exportservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type DownloadExportTaskLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDownloadExportTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DownloadExportTaskLogic {
	return &DownloadExportTaskLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DownloadExportTaskLogic) DownloadExportTask(in *adminpb.DownloadExportTaskRequest) (*adminpb.DownloadExportTaskResponse, error) {
	task, err := l.svcCtx.ExportTaskModel.FindOwned(l.ctx, in.GetActor(), in.Id, true)
	if err != nil {
		return nil, exportTaskError(err)
	}
	if task.Status != "succeeded" {
		return nil, xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, "导出尚未完成")
	}
	if task.Type == "users" {
		rows, err := exportedUserRows(task)
		if err != nil {
			return nil, exportTaskError(err)
		}
		actor := model.UserActor{UserId: in.GetActor().GetUserId(), DeptId: in.GetActor().GetDeptId()}
		if err := model.CheckExportedUserScope(l.ctx, l.svcCtx.DB, actor, rows); err != nil {
			return nil, exportTaskError(err)
		}
	} else if task.Type != "audit" {
		return nil, xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	return &adminpb.DownloadExportTaskResponse{FileName: task.ResultName, Content: task.ResultContent}, nil
}
