package deviceservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteDeviceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteDeviceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteDeviceLogic {
	return &DeleteDeviceLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *DeleteDeviceLogic) DeleteDevice(in *adminpb.DeleteDeviceRequest) (*adminpb.NoDataResponse, error) {
	actor, err := deviceActor(in.GetActor())
	if err != nil {
		return nil, err
	}
	if in.Id < 1 || in.Version < 1 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	err = l.svcCtx.BizDeviceModel.DeleteDevice(l.ctx, actor, in.Id, in.Version)
	if err != nil {
		return nil, deviceError(l.Logger, err)
	}
	return &adminpb.NoDataResponse{}, nil
}
