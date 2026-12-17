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

type GetDeviceListLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetDeviceListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetDeviceListLogic {
	return &GetDeviceListLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *GetDeviceListLogic) GetDeviceList(in *adminpb.GetDeviceListRequest) (*adminpb.GetDeviceListResponse, error) {
	actor, err := deviceActor(in.GetActor())
	if err != nil {
		return nil, err
	}
	if in.Page < 0 || in.PageSize < 0 || in.PageSize > 100 || utf8.RuneCountInString(in.Keyword) > 128 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	page, size := in.Page, in.PageSize
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = 20
	}
	rows, total, err := l.svcCtx.BizDeviceModel.ListDevices(l.ctx, actor, strings.TrimSpace(in.Keyword), page, size)
	if err != nil {
		return nil, deviceError(l.Logger, err)
	}
	return deviceList(rows, total), nil
}
