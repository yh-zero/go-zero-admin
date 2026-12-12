package user_test

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/api/internal/logic/profile"
	"go-zero-admin/application/admin/api/internal/logic/user"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/profileservice"
	"go-zero-admin/application/admin/rpc/client/userservice"
	"go-zero-admin/application/file/rpc/client/fileservice"
	"google.golang.org/grpc"
)

type avatarClient struct {
	userservice.UserService
	profileservice.ProfileService
	info          *adminpb.UserInfo
	userUpdate    *adminpb.UpdateUserRequest
	profileUpdate *adminpb.UpdateProfileRequest
}

func (c *avatarClient) GetProfile(context.Context, *adminpb.GetProfileRequest, ...grpc.CallOption) (*adminpb.GetProfileResponse, error) {
	return &adminpb.GetProfileResponse{User: c.info}, nil
}

func (c *avatarClient) GetUser(context.Context, *adminpb.GetUserRequest, ...grpc.CallOption) (*adminpb.GetUserResponse, error) {
	return &adminpb.GetUserResponse{User: c.info}, nil
}

func (c *avatarClient) GetUserList(context.Context, *adminpb.GetUserListRequest, ...grpc.CallOption) (*adminpb.GetUserListResponse, error) {
	return &adminpb.GetUserListResponse{List: []*adminpb.UserInfo{c.info}, Page: &adminpb.PageResponse{Total: 1}}, nil
}

func (c *avatarClient) UpdateUser(_ context.Context, in *adminpb.UpdateUserRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	c.userUpdate = in
	return &adminpb.NoDataResponse{}, nil
}

func (c *avatarClient) UpdateProfile(_ context.Context, in *adminpb.UpdateProfileRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	c.profileUpdate = in
	return &adminpb.NoDataResponse{}, nil
}

func TestAvatarVisibilityAndOmittedUpdates(t *testing.T) {
	ctx := context.WithValue(t.Context(), middleware.CtxKeyUserID, int64(7))
	c := &avatarClient{info: &adminpb.UserInfo{Id: 7, AvatarFileId: 9, AvatarUrl: "/avatar"}}
	s := &svc.ServiceContext{UserRpc: c, ProfileRpc: c, Validator: svc.NewValidator()}
	for _, enabled := range []bool{false, true} {
		var id int64
		var url string
		if enabled {
			s.FileRpc = struct{ fileservice.FileService }{}
			id, url = 9, "/avatar"
		}
		p, err := profile.NewGetProfileLogic(ctx, s).GetProfile(&types.GetProfileReq{})
		if err != nil || p.User.AvatarFileId != id || p.User.AvatarUrl != url {
			t.Fatalf("启用=%v，个人资料头像异常：%v", enabled, err)
		}
		u, err := user.NewGetUserLogic(ctx, s).GetUser(&types.GetUserReq{Id: 7})
		if err != nil || u.User.AvatarFileId != id || u.User.AvatarUrl != url {
			t.Fatalf("启用=%v，用户详情头像异常：%v", enabled, err)
		}
		list, err := user.NewGetUserListLogic(ctx, s).GetUserList(&types.GetUserListReq{})
		if err != nil || len(list.List) != 1 || list.List[0].AvatarFileId != id || list.List[0].AvatarUrl != url {
			t.Fatalf("启用=%v，列表头像异常：%v", enabled, err)
		}
		nick := "updated"
		c.userUpdate, c.profileUpdate = nil, nil
		_, err = profile.NewUpdateProfileLogic(ctx, s).UpdateProfile(&types.UpdateProfileReq{Nickname: &nick})
		if err != nil || c.profileUpdate == nil || c.profileUpdate.AvatarFileId != nil {
			t.Fatalf("编辑资料不得清空原头像：%v", err)
		}
		_, err = user.NewUpdateUserLogic(ctx, s).UpdateUser(&types.UpdateUserReq{Id: 7, Nickname: &nick})
		if err != nil || c.userUpdate == nil || c.userUpdate.AvatarFileId != nil {
			t.Fatalf("编辑用户不得清空原头像：%v", err)
		}
	}
}
