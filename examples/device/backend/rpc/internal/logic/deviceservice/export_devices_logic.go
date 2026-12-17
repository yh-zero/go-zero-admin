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

type ExportDevicesLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewExportDevicesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ExportDevicesLogic {
	return &ExportDevicesLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *ExportDevicesLogic) ExportDevices(in *adminpb.ExportDevicesRequest) (*adminpb.GetDeviceListResponse, error) {
	actor, err := deviceActor(in.GetActor())
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Keyword) > 128 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	rows, err := l.svcCtx.BizDeviceModel.ExportDevices(l.ctx, actor, strings.TrimSpace(in.Keyword))
	if err != nil {
		return nil, deviceError(l.Logger, err)
	}
	return deviceList(rows, int64(len(rows))), nil
}
