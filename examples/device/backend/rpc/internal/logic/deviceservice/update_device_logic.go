package deviceservicelogic

import (
	"context"
	"strings"
	"unicode/utf8"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateDeviceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUpdateDeviceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateDeviceLogic {
	return &UpdateDeviceLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *UpdateDeviceLogic) UpdateDevice(in *adminpb.UpdateDeviceRequest) (*adminpb.NoDataResponse, error) {
	actor, err := deviceActor(in.GetActor())
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if in.Id < 1 || in.Version < 1 || name == "" || utf8.RuneCountInString(in.Name) > 128 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	err = l.svcCtx.BizDeviceModel.UpdateDevice(l.ctx, actor, in.Id, in.Version, name)
	if err != nil {
		return nil, deviceError(l.Logger, err)
	}
	return &adminpb.NoDataResponse{}, nil
}
