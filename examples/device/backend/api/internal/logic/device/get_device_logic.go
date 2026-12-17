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

type GetDeviceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetDeviceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetDeviceLogic {
	return &GetDeviceLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *GetDeviceLogic) GetDevice(req *types.GetDeviceReq) (*types.GetDeviceResp, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	resp, err := l.svcCtx.DeviceRpc.GetDevice(l.ctx, &adminpb.GetDeviceRequest{
		Actor: middleware.ActorFromContext(l.ctx), Id: req.Id,
	})
	if err != nil {
		return nil, err
	}
	if resp.Device == nil {
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	return &types.GetDeviceResp{Device: deviceInfo(resp.Device)}, nil
}
