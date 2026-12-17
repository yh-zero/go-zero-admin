package device

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/deviceservice"
	"go-zero-admin/pkg/xerr"

	"github.com/go-playground/validator/v10"
	"google.golang.org/grpc"
)

type deviceClient struct {
	deviceservice.DeviceService
	created *adminpb.CreateDeviceRequest
}

func (c *deviceClient) CreateDevice(_ context.Context, req *adminpb.CreateDeviceRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	c.created = req
	return &adminpb.NoDataResponse{}, nil
}

func TestCreateDeviceUsesSession(t *testing.T) {
	ctx := context.WithValue(t.Context(), middleware.CtxKeyUserID, int64(7))
	ctx = context.WithValue(ctx, middleware.CtxKeyDeptId, int64(2))
	client := new(deviceClient)
	l := NewCreateDeviceLogic(ctx, &svc.ServiceContext{DeviceRpc: client, Validator: validator.New()})
	_, err := l.CreateDevice(&types.CreateDeviceReq{Name: "缺少编号"})
	if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != xerr.REQUEST_PARAM_ERROR || client.created != nil {
		t.Fatalf("参数校验未生效: %v", err)
	}
	_, err = l.CreateDevice(&types.CreateDeviceReq{AssetCode: "A-1", Name: "设备"})
	got := client.created
	if err != nil || got.GetActor().GetUserId() != 7 || got.GetActor().GetDeptId() != 2 || got.AssetCode != "A-1" || got.Name != "设备" {
		t.Fatalf("未正确传递会话及设备资料: %v", err)
	}
}
