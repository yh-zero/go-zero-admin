package menuservicelogic

import (
	"context"
	"slices"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
)

type captureMenuModel struct {
	model.SysMenuModel
	patch model.MenuPatch
}

func (m *captureMenuModel) UpdatePartial(_ context.Context, _ uint64, patch model.MenuPatch) error {
	m.patch = patch
	return model.ErrInvalidMutation
}

func TestMenuMappingRPCUpdates(t *testing.T) {
	m := &captureMenuModel{}
	logic := NewUpdateMenuLogic(t.Context(), &svc.ServiceContext{SysMenuModel: m})
	for _, tc := range []struct {
		in      *adminpb.UpdateMenuRequest
		present bool
	}{
		{&adminpb.UpdateMenuRequest{}, false},
		{&adminpb.UpdateMenuRequest{UpdateApiIds: true}, true},
		{&adminpb.UpdateMenuRequest{ApiIds: []int64{7}}, true},
	} {
		tc.in.Actor = &adminpb.Actor{UserId: 12, DeptId: 5}
		_, err := logic.UpdateMenu(tc.in)
		if err == nil || (m.patch.ApiIds != nil) != tc.present || !slices.Equal(m.patch.ApiIds, tc.in.ApiIds) ||
			m.patch.Actor.UserId != 12 || m.patch.Actor.DeptId != 5 {
			t.Fatalf("RPC 更新字段或执行身份不符: %+v", m.patch)
		}
	}
}

type permissionRows struct {
	model.SysPermissionModel
	ids []int64
}

func (p *permissionRows) ListByMenuIDs(_ context.Context, ids []int64) ([]model.PermissionRoute, error) {
	p.ids = ids
	return []model.PermissionRoute{{MenuID: 2, ApiID: 9}, {MenuID: 2, ApiID: 15}}, nil
}

func TestMenuManagementReadMapsAllIDs(t *testing.T) {
	p := &permissionRows{}
	items, err := menusWithPermissions(t.Context(), p, []*model.MenuRow{{Id: 2}, {Id: 5}})
	if err != nil || !slices.Equal(p.ids, []int64{2, 5}) || !slices.Equal(items[0].ApiIds, []int64{9, 15}) || len(items[1].ApiIds) != 0 {
		t.Fatalf("管理菜单映射不完整: %v, %v", items, err)
	}
}
