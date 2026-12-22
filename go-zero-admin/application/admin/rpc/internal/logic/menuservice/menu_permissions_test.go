package menuservicelogic

import (
	"context"
	"slices"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	apiservicelogic "go-zero-admin/application/admin/rpc/internal/logic/apiservice"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/casbinauth"
	"go-zero-admin/pkg/xerr"
)

type permissionUser struct{ model.SysUserModel }

func (permissionUser) ResolveAccessContext(context.Context, int64, *int64) (*model.AccessContext, error) {
	return &model.AccessContext{Status: 1, DeptID: 5, ResolvedDeptID: new(int64(5)), Revision: 1}, nil
}

type permissionPolicies struct{ model.CasbinRuleModel }

func (permissionPolicies) CurrentRevision(context.Context) (int64, error) { return 1, nil }

func (permissionPolicies) ReadPolicySnapshot(context.Context) (int64, []casbinauth.PolicyRule, error) {
	return 1, []casbinauth.PolicyRule{
		{Ptype: "p", V0: "user:12", V1: "dept:5", V2: "/v1/sys/menu/7", V3: "PUT"},
		{Ptype: "p", V0: "user:12", V1: "dept:5", V2: "/v1/sys/menu/create", V3: "POST"},
		{Ptype: "p", V0: "user:12", V1: "dept:5", V2: "/v1/sys/menu/9", V3: "DELETE"},
		{Ptype: "p", V0: "user:12", V1: "dept:5", V2: "/v1/sys/api/8", V3: "DELETE"},
	}, nil
}

func permissionContext(t *testing.T) *svc.ServiceContext {
	t.Helper()
	holder, err := casbinauth.NewHolder(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &svc.ServiceContext{
		Enforcer: holder, CasbinRuleModel: permissionPolicies{}, SysPolicyStateModel: permissionPolicies{},
		SysUserModel: permissionUser{},
	}
}

type captureMenuModel struct {
	model.SysMenuModel
	patch   model.MenuPatch
	creator model.UserActor
	deleted uint64
}

func (m *captureMenuModel) SoftDeleteSubtree(_ context.Context, id uint64) (int64, error) {
	m.deleted = id
	return 0, model.ErrNotFound
}

type captureApiModel struct {
	model.SysApiModel
	deleted int64
}

func (m *captureApiModel) DeleteWithCache(_ context.Context, id int64) error {
	m.deleted = id
	return model.ErrNotFound
}

func (m *captureMenuModel) CreateWithPermissions(_ context.Context, _ *model.SysMenu, _ []int64, actor model.UserActor) error {
	m.creator = actor
	return model.ErrRoleMenuAssignmentDenied
}

func (m *captureMenuModel) UpdatePartial(_ context.Context, _ uint64, patch model.MenuPatch) error {
	m.patch = patch
	return model.ErrInvalidMutation
}

func TestMenuMappingRPCUpdates(t *testing.T) {
	m := &captureMenuModel{}
	s := permissionContext(t)
	s.SysMenuModel = m
	logic := NewUpdateMenuLogic(t.Context(), s)
	for _, tc := range []struct {
		in      *adminpb.UpdateMenuRequest
		present bool
	}{
		{&adminpb.UpdateMenuRequest{}, false},
		{&adminpb.UpdateMenuRequest{UpdateApiIds: true}, true},
		{&adminpb.UpdateMenuRequest{ApiIds: []int64{7}}, true},
	} {
		tc.in.Actor = &adminpb.Actor{UserId: 12, DeptId: 5}
		tc.in.MenuId = 7
		_, err := logic.UpdateMenu(tc.in)
		if err == nil || (m.patch.ApiIds != nil) != tc.present || !slices.Equal(m.patch.ApiIds, tc.in.ApiIds) ||
			m.patch.Actor.UserId != 12 || m.patch.Actor.DeptId != 5 {
			t.Fatalf("RPC 更新字段或执行身份不符: %+v", m.patch)
		}
	}
}

// 菜单和 API 是同一套授权映射的两端。不能把编辑某个菜单的操作权当作删除、查询或委派权。
func TestMenuAndApiManagementPermissions(t *testing.T) {
	ctx := t.Context()
	s := permissionContext(t)
	checkDenied := func(_ any, err error) {
		t.Helper()
		if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != xerr.PERMISSION_DENIED {
			t.Fatalf("应在调用业务模型前拒绝未授权请求，实际 %v", err)
		}
	}
	for _, a := range []*adminpb.Actor{nil, {UserId: 13, DeptId: 5}, {UserId: 12, DeptId: 6}} {
		checkDenied(NewCreateMenuLogic(ctx, s).CreateMenu(&adminpb.CreateMenuRequest{Actor: a}))
		checkDenied(NewUpdateMenuLogic(ctx, s).UpdateMenu(&adminpb.UpdateMenuRequest{Actor: a, MenuId: 7}))
		checkDenied(NewDeleteMenuLogic(ctx, s).DeleteMenu(&adminpb.DeleteMenuRequest{Actor: a, MenuId: 7}))
		checkDenied(apiservicelogic.NewDeleteApiLogic(ctx, s).DeleteApi(&adminpb.DeleteApiRequest{Actor: a, ApiId: 8}))
	}
	actor := &adminpb.Actor{UserId: 12, DeptId: 5}
	checkDenied(NewGetMenuTreeLogic(ctx, s).GetMenuTree(&adminpb.GetMenuTreeRequest{Actor: actor}))
	checkDenied(NewGetMenuListLogic(ctx, s).GetMenuList(&adminpb.GetMenuListRequest{Actor: actor}))
	checkDenied(NewGetMenuLogic(ctx, s).GetMenu(&adminpb.GetMenuRequest{Actor: actor, MenuId: 7}))
	checkDenied(NewDeleteMenuLogic(ctx, s).DeleteMenu(&adminpb.DeleteMenuRequest{Actor: actor, MenuId: 7}))
	checkDenied(NewUpdateMenuLogic(ctx, s).UpdateMenu(&adminpb.UpdateMenuRequest{Actor: actor, MenuId: 8}))
	checkDenied(apiservicelogic.NewGetApiListLogic(ctx, s).GetApiList(&adminpb.GetApiListRequest{Actor: actor}))
	checkDenied(apiservicelogic.NewDeleteApiLogic(ctx, s).DeleteApi(&adminpb.DeleteApiRequest{Actor: actor, ApiId: 7}))

	m := &captureMenuModel{}
	s.SysMenuModel = m
	checkDenied(NewCreateMenuLogic(ctx, s).CreateMenu(&adminpb.CreateMenuRequest{Actor: actor, ApiIds: []int64{8}}))
	if m.creator.UserId != 12 || m.creator.DeptId != 5 {
		t.Fatal("有创建操作权限后仍须按原身份校验映射委派")
	}
	// 精确路径授权只放行目标 ID。用未找到模拟模型返回，避免发送真实策略变更通知。
	api := &captureApiModel{}
	s.SysApiModel = api
	if _, err := NewDeleteMenuLogic(ctx, s).DeleteMenu(&adminpb.DeleteMenuRequest{Actor: actor, MenuId: 9}); err == nil || m.deleted != 9 {
		t.Fatalf("指定菜单的删除请求未到达模型: %v", err)
	}
	if _, err := apiservicelogic.NewDeleteApiLogic(ctx, s).DeleteApi(&adminpb.DeleteApiRequest{Actor: actor, ApiId: 8}); err == nil || api.deleted != 8 {
		t.Fatalf("指定 API 的删除请求未到达模型: %v", err)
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
