package exportservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetExportTaskLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetExportTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetExportTaskLogic {
	return &GetExportTaskLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetExportTaskLogic) GetExportTask(in *adminpb.GetExportTaskRequest) (*adminpb.GetExportTaskResponse, error) {
	task, err := l.svcCtx.ExportTaskModel.FindOwned(l.ctx, in.GetActor(), in.Id, false)
	if err != nil {
		return nil, exportTaskError(err)
	}
	return &adminpb.GetExportTaskResponse{Task: mapExportTask(task)}, nil
}
