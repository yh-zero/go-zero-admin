// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package export

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetExportTaskLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetExportTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetExportTaskLogic {
	return &GetExportTaskLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetExportTaskLogic) GetExportTask(req *types.GetExportTaskReq) (resp *types.GetExportTaskResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	result, err := l.svcCtx.ExportRpc.GetExportTask(l.ctx, &adminpb.GetExportTaskRequest{Actor: middleware.ActorFromContext(l.ctx), Id: req.Id})
	if err != nil {
		return nil, err
	}
	return &types.GetExportTaskResp{Task: mapExportTask(result.Task)}, nil
}
