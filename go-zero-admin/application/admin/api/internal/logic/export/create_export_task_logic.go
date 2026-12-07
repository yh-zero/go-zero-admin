// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package export

import (
	"context"

	"encoding/json"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

func validExportParams(params string) bool {
	if params == "" {
		return true
	}
	var object map[string]any
	return json.Unmarshal([]byte(params), &object) == nil && object != nil
}

type CreateExportTaskLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewCreateExportTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateExportTaskLogic {
	return &CreateExportTaskLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CreateExportTaskLogic) CreateExportTask(req *types.CreateExportTaskReq) (resp *types.CreateExportTaskResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil || !validExportParams(req.Params) {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	params := req.Params
	if params == "" {
		params = "{}"
	}
	result, err := l.svcCtx.ExportRpc.CreateExportTask(l.ctx, &adminpb.CreateExportTaskRequest{Actor: middleware.ActorFromContext(l.ctx), Type: req.Type, Params: params})
	if err != nil {
		return nil, err
	}
	return &types.CreateExportTaskResp{Task: mapExportTask(result.Task)}, nil
}
