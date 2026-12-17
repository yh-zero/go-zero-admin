package deviceservicelogic

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type deviceListStore struct {
	model.BizDeviceModel
	actor      model.UserActor
	page, size int64
	keyword    string
}

func (s *deviceListStore) ListDevices(_ context.Context, actor model.UserActor, keyword string, page, size int64) ([]model.DeviceRow, int64, error) {
	s.actor, s.keyword, s.page, s.size = actor, keyword, page, size
	return nil, 0, nil
}

func TestDeviceRequests(t *testing.T) {
	store := new(deviceListStore)
	s := &svc.ServiceContext{BizDeviceModel: store}
	ctx := t.Context()
	a := &adminpb.Actor{UserId: 31, DeptId: 3}
	list := NewGetDeviceListLogic(ctx, s)
	resp, err := list.GetDeviceList(&adminpb.GetDeviceListRequest{Actor: a, Keyword: " 盘点 "})
	if err != nil || resp.List == nil || store.keyword != "盘点" || store.page != 1 || store.size != 20 ||
		store.actor.UserId != 31 || store.actor.DeptId != 3 || store.actor.OwnAccount {
		t.Fatalf("默认分页或操作者不正确: %+v %v", store, err)
	}
	check := func(err error, expected uint32) {
		t.Helper()
		if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != expected {
			t.Fatalf("期望业务码 %d，实际 %v", expected, err)
		}
	}
	_, err = list.GetDeviceList(&adminpb.GetDeviceListRequest{})
	check(err, xerr.PERMISSION_DENIED)
	_, err = list.GetDeviceList(&adminpb.GetDeviceListRequest{Actor: a, PageSize: 101})
	check(err, xerr.REQUEST_PARAM_ERROR)
	_, err = NewGetDeviceLogic(ctx, s).GetDevice(&adminpb.GetDeviceRequest{Actor: a})
	check(err, xerr.REQUEST_PARAM_ERROR)
	_, err = NewCreateDeviceLogic(ctx, s).CreateDevice(&adminpb.CreateDeviceRequest{Actor: a, AssetCode: " ", Name: "名称"})
	check(err, xerr.REQUEST_PARAM_ERROR)
	_, err = NewUpdateDeviceLogic(ctx, s).UpdateDevice(&adminpb.UpdateDeviceRequest{Actor: a, Id: 1, Version: 1, Name: strings.Repeat("测", 129)})
	check(err, xerr.REQUEST_PARAM_ERROR)
	_, err = NewDeleteDeviceLogic(ctx, s).DeleteDevice(&adminpb.DeleteDeviceRequest{Actor: a, Id: 1})
	check(err, xerr.REQUEST_PARAM_ERROR)
	_, err = NewExportDevicesLogic(ctx, s).ExportDevices(&adminpb.ExportDevicesRequest{Actor: a, Keyword: strings.Repeat("测", 129)})
	check(err, xerr.REQUEST_PARAM_ERROR)
}

func TestDeviceErrors(t *testing.T) {
	for err, code := range map[error]uint32{
		model.ErrDeviceCodeExists: 409, model.ErrEditConflict: 409, model.ErrNotFound: 404,
		model.ErrDeviceExportLimit: 400, model.ErrDataScopeDenied: 403, errors.New("内部错误"): xerr.DB_ERROR,
	} {
		got, ok := xerr.AsCodeError(deviceError(logx.WithContext(t.Context()), err))
		if !ok || got.GetErrCode() != code || strings.Contains(got.GetErrMsg(), "内部错误") {
			t.Fatalf("%v 映射错误: %v", err, got)
		}
	}
}
