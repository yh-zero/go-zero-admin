package userservicelogic

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type permissionUsers struct {
	model.SysUserModel
	actorErr, targetErr, findErr, scopeErr error
}

func (m permissionUsers) IsSuperAdmin(_ context.Context, id int64) (bool, error) {
	if id == 1 {
		return true, m.actorErr
	}
	return false, m.targetErr
}

func (m permissionUsers) FindScopedUser(context.Context, int64, model.UserActor) (*model.SysUser, error) {
	return &model.SysUser{Status: 1}, m.findErr
}

func (m permissionUsers) DescribeUserScope(context.Context, model.UserActor) (model.UserScopeDescription, error) {
	return model.UserScopeDescription{}, m.scopeErr
}

type permissionDepts struct {
	model.SysDeptModel
	err error
}

func (m permissionDepts) ListMyDepartments(context.Context, int64, bool, bool) ([]*model.DeptRow, error) {
	return nil, m.err
}

type permissionMenus struct {
	model.SysMenuModel
	err error
}

func (m permissionMenus) ListUserPermissionResources(context.Context, []string) ([]model.UserPermissionResource, error) {
	return nil, m.err
}

func TestGetUserPermissionsReadErrors(t *testing.T) {
	timeout := fmt.Errorf("查询超时: %w", context.DeadlineExceeded)
	for _, tc := range []struct {
		name             string
		users            permissionUsers
		deptErr, menuErr error
		want             uint32
	}{
		{"操作者角色", permissionUsers{actorErr: context.Canceled}, nil, nil, xerr.REQUEST_CANCELED},
		{"数据越界", permissionUsers{findErr: model.ErrDataScopeDenied}, nil, nil, xerr.PERMISSION_DENIED},
		{"目标角色", permissionUsers{targetErr: timeout}, nil, nil, xerr.REQUEST_TIMEOUT},
		{"可选部门", permissionUsers{}, context.Canceled, nil, xerr.REQUEST_CANCELED},
		{"数据范围", permissionUsers{scopeErr: timeout}, nil, nil, xerr.REQUEST_TIMEOUT},
		{"菜单资源", permissionUsers{}, nil, context.Canceled, xerr.REQUEST_CANCELED},
		{"数据库故障", permissionUsers{}, errors.New("查询失败"), nil, xerr.DB_ERROR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logic := NewGetUserPermissionsLogic(t.Context(), &svc.ServiceContext{
				SysUserModel: tc.users, SysDeptModel: permissionDepts{err: tc.deptErr}, SysMenuModel: permissionMenus{err: tc.menuErr},
			})
			resp, err := logic.GetUserPermissions(&adminpb.GetUserPermissionsRequest{Actor: &adminpb.Actor{UserId: 1}, UserId: 2})
			if ce, ok := xerr.AsCodeError(err); resp != nil || !ok || ce.GetErrCode() != tc.want {
				t.Fatalf("预期无结果且业务码为 %d，实际错误 %v", tc.want, err)
			}
		})
	}
}
