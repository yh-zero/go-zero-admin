package menuservicelogic

import (
	"context"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
)

// menuRowToPb 统一 MenuRow → pb 映射，避免各 logic 重复
func menuRowToPb(r *model.MenuRow) *adminpb.MenuInfo {
	return &adminpb.MenuInfo{
		Id: r.Id, ParentId: r.ParentId, Title: r.Title, Name: r.Name, Type: r.Type,
		Path: r.Path, Component: r.Component, PermCode: r.PermCode, Icon: r.Icon,
		Sort: r.Sort, Visible: r.Visible, Status: r.Status, CreatedAt: r.CreatedAt,
	}
}

func menuRowsToPb(rows []*model.MenuRow) []*adminpb.MenuInfo {
	list := make([]*adminpb.MenuInfo, 0, len(rows))
	for _, r := range rows {
		list = append(list, menuRowToPb(r))
	}
	return list
}

// 管理列表按页批量读取映射，个人导航不需要关联 API。
func menusWithPermissions(ctx context.Context, permissions model.SysPermissionModel, rows []*model.MenuRow) ([]*adminpb.MenuInfo, error) {
	menus := menuRowsToPb(rows)
	if len(menus) == 0 {
		return menus, nil
	}
	ids := make([]int64, 0, len(menus))
	byID := make(map[int64]*adminpb.MenuInfo, len(menus))
	for _, menu := range menus {
		ids = append(ids, menu.Id)
		byID[menu.Id] = menu
	}
	routes, err := permissions.ListByMenuIDs(ctx, ids)
	if err != nil {
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	for _, route := range routes {
		menu := byID[route.MenuID]
		menu.ApiIds = append(menu.ApiIds, route.ApiID)
	}
	return menus, nil
}
