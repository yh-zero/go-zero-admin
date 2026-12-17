package menu

import (
	"context"
	"slices"
	"testing"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/menuservice"
	"go-zero-admin/application/ai/rpc/client/aiservice"
	"google.golang.org/grpc"
)

type aiMenuStub struct{ menuservice.MenuService }

func (aiMenuStub) GetMyMenus(context.Context, *adminpb.GetMyMenusRequest, ...grpc.CallOption) (*adminpb.GetMyMenusResponse, error) {
	return &adminpb.GetMyMenusResponse{List: []*adminpb.MenuInfo{
		{Type: 2, Path: "/airport"},
		{Type: 1, Path: "/ai"},
		{Type: 2, Path: "/ai/chat", Component: "ai_chat"},
		{Type: 3, PermCode: "ai:chat:use"},
		{Type: 3, PermCode: "sys:user:list"},
	}}, nil
}

func (aiMenuStub) GetMyPermCodes(context.Context, *adminpb.GetMyPermCodesRequest, ...grpc.CallOption) (*adminpb.GetMyPermCodesResponse, error) {
	return &adminpb.GetMyPermCodesResponse{Codes: []string{"ai:chat:use", "sys:user:list"}}, nil
}

func TestAiMenusRequireConfiguredRpc(t *testing.T) {
	s := &svc.ServiceContext{Validator: svc.NewValidator(), MenuRpc: aiMenuStub{}}
	for _, enabled := range []bool{false, true} {
		want, count := []string{"sys:user:list"}, 2
		if enabled {
			s.AiRpc = struct{ aiservice.AiService }{}
			want = []string{"ai:chat:use", "sys:user:list"}
			count = 5
		}
		menus, err := NewGetMyMenusLogic(t.Context(), s).GetMyMenus(&types.GetMyMenusReq{})
		if err != nil || len(menus.List) != count || menus.List[0].Path != "/airport" || !slices.Equal(menus.PermCodes, want) {
			t.Fatalf("菜单启用=%t，结果不匹配 %v", enabled, err)
		}
		codes, err := NewGetMyPermCodesLogic(t.Context(), s).GetMyPermCodes(&types.GetMyPermCodesReq{})
		if err != nil || !slices.Equal(codes.Codes, want) {
			t.Fatalf("权限码启用=%t，结果不匹配 %v", enabled, err)
		}
	}
}
