package menu

import (
	"context"
	"slices"
	"testing"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/menuservice"
	"go-zero-admin/application/file/rpc/client/fileservice"
	"google.golang.org/grpc"
)

type fileMenuStub struct{ menuservice.MenuService }

func (fileMenuStub) GetMyMenus(context.Context, *adminpb.GetMyMenusRequest, ...grpc.CallOption) (*adminpb.GetMyMenusResponse, error) {
	return &adminpb.GetMyMenusResponse{List: []*adminpb.MenuInfo{
		{Path: "/sys/user", Type: 2, PermCode: "sys:user:list"},
		{Type: 3, PermCode: "sys:user:add"}, {Type: 3, PermCode: "sys:user:add"}, {Type: 3},
		{Type: 3, Path: "/sys/file/", PermCode: "sys:file:delete"},
		{Type: 3, PermCode: "sys:file:upload"}, {Type: 3, PermCode: "sys:app:user:avatar"},
	}}, nil
}
func (fileMenuStub) GetMyPermCodes(context.Context, *adminpb.GetMyPermCodesRequest, ...grpc.CallOption) (*adminpb.GetMyPermCodesResponse, error) {
	return &adminpb.GetMyPermCodesResponse{Codes: []string{"sys:user:add", "sys:file:delete", "sys:file:upload", "sys:app:user:avatar"}}, nil
}
func TestFileMenuVisibility(t *testing.T) {
	s := &svc.ServiceContext{Validator: svc.NewValidator(), MenuRpc: fileMenuStub{}}
	for _, enabled := range []bool{false, true} {
		want := []string{"sys:user:add"}
		if enabled {
			s.FileRpc = struct{ fileservice.FileService }{}
			want = append(want, "sys:file:delete", "sys:file:upload", "sys:app:user:avatar")
		}
		m, err := NewGetMyMenusLogic(t.Context(), s).GetMyMenus(&types.GetMyMenusReq{})
		if err != nil || len(m.List) != len(want)+3 || m.List[0].Path != "/sys/user" || !slices.Equal(m.PermCodes, want) {
			t.Fatalf("启用=%v，菜单异常：%v %v", enabled, m, err)
		}
		c, err := NewGetMyPermCodesLogic(t.Context(), s).GetMyPermCodes(&types.GetMyPermCodesReq{})
		if err != nil || !slices.Equal(c.Codes, want) {
			t.Fatalf("启用=%v，权限异常：%v %v", enabled, c, err)
		}
	}
}
