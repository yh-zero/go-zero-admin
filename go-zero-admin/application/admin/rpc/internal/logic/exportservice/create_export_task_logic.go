package exportservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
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
	id, err := l.svcCtx.ExportTaskModel.Create(l.ctx, in.Actor, in.Type, in.Params)
	if err != nil {
		return nil, exportTaskError(err)
	}
	go l.runExportTask(id)
	task, err := l.svcCtx.ExportTaskModel.Find(l.ctx, id)
	if err != nil {
		return nil, exportTaskError(err)
	}
	return &adminpb.CreateExportTaskResponse{Task: mapExportTask(task)}, nil
}
