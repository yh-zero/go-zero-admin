package deviceservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetDeviceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetDeviceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetDeviceLogic {
	return &GetDeviceLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *GetDeviceLogic) GetDevice(in *adminpb.GetDeviceRequest) (*adminpb.GetDeviceResponse, error) {
	actor, err := deviceActor(in.GetActor())
	if err != nil {
		return nil, err
	}
	if in.Id < 1 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	row, err := l.svcCtx.BizDeviceModel.FindDevice(l.ctx, actor, in.Id)
	if err != nil {
		return nil, deviceError(l.Logger, err)
	}
	return &adminpb.GetDeviceResponse{Device: deviceInfo(row)}, nil
}
