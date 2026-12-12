package exportservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type CreateExportTaskLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateExportTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateExportTaskLogic {
	return &CreateExportTaskLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *CreateExportTaskLogic) CreateExportTask(in *adminpb.CreateExportTaskRequest) (*adminpb.CreateExportTaskResponse, error) {
	if in.Type == "users" {
		actor := model.UserActor{UserId: in.GetActor().GetUserId(), DeptId: in.GetActor().GetDeptId()}
		if err := model.CheckUserExportScope(l.ctx, l.svcCtx.DB.QueryRowsCtx, actor); err != nil {
			return nil, exportTaskError(err)
		}
	}
	id, err := l.svcCtx.ExportTaskModel.Create(l.ctx, in.Actor, in.Type, in.Params)
	if err != nil {
		return nil, exportTaskError(err)
	}
	l.svcCtx.ExportWorker.Wake()
	task, err := l.svcCtx.ExportTaskModel.FindOwned(l.ctx, in.GetActor(), id, false)
	if err != nil {
		return nil, exportTaskError(err)
	}
	return &adminpb.CreateExportTaskResponse{Task: mapExportTask(task)}, nil
}
