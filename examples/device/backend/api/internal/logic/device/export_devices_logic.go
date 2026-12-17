package device

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type ExportDevicesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewExportDevicesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ExportDevicesLogic {
	return &ExportDevicesLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *ExportDevicesLogic) ExportDevices(req *types.ExportDevicesReq) ([]*adminpb.DeviceInfo, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	resp, err := l.svcCtx.DeviceRpc.ExportDevices(l.ctx, &adminpb.ExportDevicesRequest{
		Actor: middleware.ActorFromContext(l.ctx), Keyword: req.Keyword,
	})
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.Total != int64(len(resp.List)) || resp.Total > 1000 {
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	return resp.List, nil
}
