package api

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/apiservice"
	"google.golang.org/grpc"
)

type managementClient struct {
	apiservice.ApiService
	list    *adminpb.GetApiListRequest
	deleted *adminpb.DeleteApiRequest
}

func (c *managementClient) GetApiList(_ context.Context, req *adminpb.GetApiListRequest, _ ...grpc.CallOption) (*adminpb.GetApiListResponse, error) {
	c.list = req
	return &adminpb.GetApiListResponse{Page: &adminpb.PageResponse{}}, nil
}

func (c *managementClient) DeleteApi(_ context.Context, req *adminpb.DeleteApiRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	c.deleted = req
	return &adminpb.NoDataResponse{}, nil
}

func TestApiManagementForwardsDepartment(t *testing.T) {
	ctx := context.WithValue(t.Context(), middleware.CtxKeyUserID, int64(12))
	ctx = context.WithValue(ctx, middleware.CtxKeyDeptId, int64(5))
	c := &managementClient{}
	s := &svc.ServiceContext{ApiRpc: c, Validator: svc.NewValidator()}
	if _, err := NewGetApiListLogic(ctx, s).GetApiList(&types.GetApiListReq{}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDeleteApiLogic(ctx, s).DeleteApi(&types.DeleteApiReq{Id: 8}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []*adminpb.Actor{c.list.GetActor(), c.deleted.GetActor()} {
		if a.GetUserId() != 12 || a.GetDeptId() != 5 {
			t.Fatal("API 管理请求未传递会话中的用户和部门")
		}
	}
	if c.deleted.ApiId != 8 {
		t.Fatal("删除目标与请求不一致")
	}
}
