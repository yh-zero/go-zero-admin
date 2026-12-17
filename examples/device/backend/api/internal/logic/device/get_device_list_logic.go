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

type GetDeviceListLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetDeviceListLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetDeviceListLogic {
	return &GetDeviceListLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *GetDeviceListLogic) GetDeviceList(req *types.GetDeviceListReq) (*types.GetDeviceListResp, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	resp, err := l.svcCtx.DeviceRpc.GetDeviceList(l.ctx, &adminpb.GetDeviceListRequest{
		Actor: middleware.ActorFromContext(l.ctx), Page: req.Page, PageSize: req.PageSize, Keyword: req.Keyword,
	})
	if err != nil {
		return nil, err
	}
	list := make([]*types.DeviceInfo, 0, len(resp.List))
	for _, row := range resp.List {
		list = append(list, deviceInfo(row))
	}
	return &types.GetDeviceListResp{List: list, Total: resp.Total}, nil
}

func deviceInfo(row *adminpb.DeviceInfo) *types.DeviceInfo {
	return &types.DeviceInfo{
		Id: row.Id, AssetCode: row.AssetCode, Name: row.Name,
		DeptId: row.DeptId, OwnerId: row.OwnerId, Version: row.Version,
	}
}
