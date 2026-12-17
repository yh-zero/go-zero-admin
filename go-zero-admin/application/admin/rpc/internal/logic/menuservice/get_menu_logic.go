package menuservicelogic

import (
	"context"
	"errors"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type GetMenuLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetMenuLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMenuLogic {
	return &GetMenuLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *GetMenuLogic) GetMenu(in *adminpb.GetMenuRequest) (*adminpb.GetMenuResponse, error) {
	if err := l.svcCtx.RequireOperation(l.ctx, in.GetActor(), fmt.Sprintf("/v1/sys/menu/%d", in.GetMenuId()), "GET"); err != nil {
		return nil, err
	}
	row, err := l.svcCtx.SysMenuModel.FindMenuRow(l.ctx, uint64(in.MenuId))
	if errors.Is(err, sqlx.ErrNotFound) {
		return nil, xerr.NewErrCode(xerr.MENU_NOT_FOUND)
	}
	if err != nil {
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	routes, err := l.svcCtx.SysPermissionModel.ListByMenuIDs(l.ctx, []int64{int64(in.MenuId)})
	if err != nil {
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	menu := menuRowToPb(row)
	for _, route := range routes {
		menu.ApiIds = append(menu.ApiIds, route.ApiID)
	}
	return &adminpb.GetMenuResponse{Menu: menu}, nil
}
