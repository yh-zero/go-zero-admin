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

type CreateDeviceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewCreateDeviceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateDeviceLogic {
	return &CreateDeviceLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *CreateDeviceLogic) CreateDevice(in *adminpb.CreateDeviceRequest) (*adminpb.NoDataResponse, error) {
	actor, err := deviceActor(in.GetActor())
	if err != nil {
		return nil, err
	}
	code, name := strings.TrimSpace(in.AssetCode), strings.TrimSpace(in.Name)
	if code == "" || name == "" || utf8.RuneCountInString(in.AssetCode) > 64 || utf8.RuneCountInString(in.Name) > 128 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	err = l.svcCtx.BizDeviceModel.CreateDevice(l.ctx, actor, code, name)
	if err != nil {
		return nil, deviceError(l.Logger, err)
	}
	return &adminpb.NoDataResponse{}, nil
}
