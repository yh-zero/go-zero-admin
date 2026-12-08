package exportservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListExportTasksLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListExportTasksLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListExportTasksLogic {
	return &ListExportTasksLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListExportTasksLogic) ListExportTasks(in *adminpb.ListExportTasksRequest) (*adminpb.ListExportTasksResponse, error) {
	rows, total, err := l.svcCtx.ExportTaskModel.ListOwned(l.ctx, in.GetActor(), in.Status, in.Page.GetPage(), in.Page.GetPageSize())
	if err != nil {
		return nil, exportTaskError(err)
	}
	resp := &adminpb.ListExportTasksResponse{List: make([]*adminpb.ExportTaskInfo, 0, len(rows)), Page: &adminpb.PageResponse{Total: total}}
	for _, row := range rows {
		resp.List = append(resp.List, mapExportTask(row))
	}
	return resp, nil
}
