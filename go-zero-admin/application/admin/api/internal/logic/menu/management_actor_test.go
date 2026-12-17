package menu

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/menuservice"
	"google.golang.org/grpc"
)

type managementClient struct {
	menuservice.MenuService
	actors []*adminpb.Actor
}

func (c *managementClient) GetMenuTree(_ context.Context, req *adminpb.GetMenuTreeRequest, _ ...grpc.CallOption) (*adminpb.GetMenuTreeResponse, error) {
	c.actors = append(c.actors, req.Actor)
	return &adminpb.GetMenuTreeResponse{}, nil
}

func (c *managementClient) GetMenuList(_ context.Context, req *adminpb.GetMenuListRequest, _ ...grpc.CallOption) (*adminpb.GetMenuListResponse, error) {
	c.actors = append(c.actors, req.Actor)
	return &adminpb.GetMenuListResponse{Page: &adminpb.PageResponse{}}, nil
}

func (c *managementClient) GetMenu(_ context.Context, req *adminpb.GetMenuRequest, _ ...grpc.CallOption) (*adminpb.GetMenuResponse, error) {
	c.actors = append(c.actors, req.Actor)
	return &adminpb.GetMenuResponse{Menu: &adminpb.MenuInfo{Id: req.MenuId}}, nil
}

func (c *managementClient) DeleteMenu(_ context.Context, req *adminpb.DeleteMenuRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	c.actors = append(c.actors, req.Actor)
	return &adminpb.NoDataResponse{}, nil
}

func TestMenuManagementForwardsDepartment(t *testing.T) {
	ctx := context.WithValue(t.Context(), middleware.CtxKeyUserID, int64(12))
	ctx = context.WithValue(ctx, middleware.CtxKeyDeptId, int64(5))
	c := &managementClient{}
	s := &svc.ServiceContext{MenuRpc: c, Validator: svc.NewValidator()}
	if _, err := NewGetMenuTreeLogic(ctx, s).GetMenuTree(&types.GetMenuTreeReq{}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewGetMenuListLogic(ctx, s).GetMenuList(&types.GetMenuListReq{}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewGetMenuLogic(ctx, s).GetMenu(&types.GetMenuReq{Id: 7}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDeleteMenuLogic(ctx, s).DeleteMenu(&types.DeleteMenuReq{Id: 7}); err != nil {
		t.Fatal(err)
	}
	if len(c.actors) != 4 {
		t.Fatalf("菜单管理 RPC 调用数量错误: %d", len(c.actors))
	}
	for i, actor := range c.actors {
		if actor.GetUserId() != 12 || actor.GetDeptId() != 5 {
			t.Fatalf("第 %d 次菜单管理请求未传递会话中的用户和部门", i+1)
		}
	}
}
