package profileservicelogic

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type accessUsers struct {
	model.SysUserModel
	row              *model.AccessContext
	err              error
	selected         *int64
	resolved, listed int
}

func (m *accessUsers) ReadAccessContext(context.Context, int64) (*model.AccessContext, error) {
	m.listed++
	return m.row, m.err
}

func (m *accessUsers) ResolveAccessContext(_ context.Context, _ int64, selected *int64) (*model.AccessContext, error) {
	m.resolved++
	m.selected = selected
	return m.row, m.err
}

func TestGetAccessContextCompatibility(t *testing.T) {
	users := &accessUsers{row: &model.AccessContext{
		Username: "fixture", Status: 1, DeptID: 3, Revision: 7, Allowed: []int64{3, 9},
	}}
	logic := NewGetAccessContextLogic(t.Context(), &svc.ServiceContext{SysUserModel: users})
	req := &adminpb.GetAccessContextRequest{UserId: 42}
	old, err := logic.GetAccessContext(req)
	if err != nil || users.listed != 1 || users.resolved != 0 || old.ResolvedDeptId != nil || !slices.Equal(old.DepartmentIds, users.row.Allowed) {
		t.Fatal("旧版请求须返回原有部门列表")
	}
	users.row.Allowed = nil
	users.row.ResolvedDeptID = new(int64(9))
	req.ResolveDepartment = true
	current, err := logic.GetAccessContext(req)
	if err != nil || users.listed != 1 || users.resolved != 1 || users.selected != nil || current.GetResolvedDeptId() != 9 ||
		current.DeptId != 3 || current.PolicyRevision != 7 || current.UserId != 42 || len(current.DepartmentIds) != 0 {
		t.Fatal("默认选择应使用同一快照的解析结果，保留主部门和版本")
	}
	users.row.DeptID = 0
	users.row.ResolvedDeptID = new(int64(0))
	req.SelectedDeptId = new(int64(0))
	current, err = logic.GetAccessContext(req)
	if err != nil || users.selected == nil || *users.selected != 0 || current.ResolvedDeptId == nil || *current.ResolvedDeptId != 0 {
		t.Fatal("显式选择 0 必须保留字段存在性")
	}
	users.row.Status = 2
	users.row.ResolvedDeptID = nil
	req.SelectedDeptId = new(int64(99))
	current, err = logic.GetAccessContext(req)
	if err != nil || current.GetStatus() != 2 || users.selected == nil || *users.selected != 99 {
		t.Fatal("账号停用必须优先返回给 API 以撤销会话")
	}
}

func TestGetAccessContextErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  *model.AccessContext
		err  error
		code uint32
	}{
		{"部门越界", &model.AccessContext{Status: 1, Revision: 1}, nil, xerr.PERMISSION_DENIED},
		{"缺少策略版本", &model.AccessContext{Status: 1}, nil, xerr.DB_ERROR},
		{"账号已删除", nil, model.ErrNotFound, xerr.USER_NOT_FOUND},
		{"查询超时", nil, fmt.Errorf("lookup: %w", context.DeadlineExceeded), xerr.REQUEST_TIMEOUT},
		{"请求取消", nil, context.Canceled, xerr.REQUEST_CANCELED},
		{"数据库故障", nil, errors.New("query failed"), xerr.DB_ERROR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users := &accessUsers{row: tc.row, err: tc.err}
			logic := NewGetAccessContextLogic(t.Context(), &svc.ServiceContext{SysUserModel: users})
			got, err := logic.GetAccessContext(&adminpb.GetAccessContextRequest{UserId: 42, ResolveDepartment: true, SelectedDeptId: new(int64(9))})
			if ce, ok := xerr.AsCodeError(err); got != nil || !ok || ce.GetErrCode() != tc.code {
				t.Fatalf("应返回业务码 %d，实际 %v", tc.code, err)
			}
		})
	}
}
