package profileservicelogic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type profileUsers struct {
	model.SysUserModel
	findErr, roleErr error
	deleted          bool
}

func (m profileUsers) FindCurrent(_ context.Context, id uint64) (*model.SysUser, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	return &model.SysUser{Id: id, DeletedAt: sql.NullTime{Valid: m.deleted}}, nil
}

func (m profileUsers) IsSuperAdmin(context.Context, int64) (bool, error) {
	return true, m.roleErr
}

func TestGetProfileQueryResult(t *testing.T) {
	for _, tc := range []struct {
		name  string
		users profileUsers
		code  uint32
	}{
		{"本人资料", profileUsers{}, xerr.SUCCESS},
		{"账号缺失", profileUsers{findErr: fmt.Errorf("lookup: %w", model.ErrNotFound)}, xerr.USER_NOT_FOUND},
		{"账号软删除", profileUsers{deleted: true}, xerr.USER_NOT_FOUND},
		{"查询失败", profileUsers{findErr: errors.New("query failed")}, xerr.DB_ERROR},
		{"查询超时", profileUsers{findErr: fmt.Errorf("lookup: %w", context.DeadlineExceeded)}, xerr.REQUEST_TIMEOUT},
		{"请求取消", profileUsers{findErr: context.Canceled}, xerr.REQUEST_CANCELED},
		{"角色查询超时", profileUsers{roleErr: context.DeadlineExceeded}, xerr.REQUEST_TIMEOUT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logic := NewGetProfileLogic(t.Context(), &svc.ServiceContext{SysUserModel: tc.users})
			resp, err := logic.GetProfile(&adminpb.GetProfileRequest{Actor: &adminpb.Actor{UserId: 7}})
			if tc.code == xerr.SUCCESS {
				if err != nil || resp.GetUser().GetId() != 7 || !resp.GetUser().GetIsSuperAdmin() {
					t.Fatal("未返回本人资料")
				}
				return
			}
			ce, ok := xerr.AsCodeError(err)
			if resp != nil || !ok || ce.GetErrCode() != tc.code || ce.GetErrMsg() != xerr.MapErrMsg(tc.code) {
				t.Fatalf("应返回业务码 %d，实际错误 %v", tc.code, err)
			}
		})
	}
}
