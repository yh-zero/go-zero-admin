package deviceservicelogic

import (
	"errors"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

func deviceActor(a *adminpb.Actor) (model.UserActor, error) {
	if a.GetUserId() <= 0 || a.GetDeptId() < 0 {
		return model.UserActor{}, xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	return model.UserActor{UserId: a.UserId, DeptId: a.DeptId}, nil
}

func deviceError(logger logx.Logger, err error) error {
	switch {
	case errors.Is(err, model.ErrNotFound):
		return xerr.NewErrCode(xerr.NOT_FOUND)
	case errors.Is(err, model.ErrDataScopeDenied):
		return xerr.NewErrCode(xerr.PERMISSION_DENIED)
	case errors.Is(err, model.ErrDeviceCodeExists):
		return xerr.NewErrCodeMsg(409, "资产编号已使用")
	case errors.Is(err, model.ErrEditConflict):
		return xerr.NewErrCodeMsg(409, "设备已变更，请刷新后再操作")
	case errors.Is(err, model.ErrDeviceExportLimit):
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, model.ErrDeviceExportLimit.Error())
	case errors.Is(err, model.ErrInvalidMutation):
		return xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	default:
		logger.Errorf("设备数据库操作失败，错误类型 %T", err)
		return xerr.NewErrCode(xerr.DB_ERROR)
	}
}

func deviceInfo(row *model.DeviceRow) *adminpb.DeviceInfo {
	return &adminpb.DeviceInfo{
		Id: row.Id, AssetCode: row.AssetCode, Name: row.Name,
		DeptId: row.DeptId, OwnerId: row.OwnerId, Version: row.Version,
	}
}

func deviceList(rows []model.DeviceRow, total int64) *adminpb.GetDeviceListResponse {
	list := make([]*adminpb.DeviceInfo, 0, len(rows))
	for i := range rows {
		list = append(list, deviceInfo(&rows[i]))
	}
	return &adminpb.GetDeviceListResponse{List: list, Total: total}
}
