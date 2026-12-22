package menuservicelogic

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type personalMenuReader struct{ model.SysMenuModel }

func (personalMenuReader) ListMenusByUser(ctx context.Context, userID, deptID int64) ([]*model.MenuRow, error) {
	if userID != 12 || deptID != 5 {
		return nil, model.ErrNotFound
	}
	return nil, ctx.Err()
}

func (personalMenuReader) ListPermCodesByUser(ctx context.Context, userID, deptID int64) ([]string, error) {
	if userID != 12 || deptID != 5 {
		return nil, model.ErrNotFound
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("读取按钮权限: %w", err)
	}
	return []string{}, nil
}

func TestPersonalMenusUseActorAndRejectReadErrors(t *testing.T) {
	ctx := t.Context()
	s := &svc.ServiceContext{SysMenuModel: personalMenuReader{}}
	actor := &adminpb.Actor{UserId: 12, DeptId: 5}
	menus := NewGetMyMenusLogic(ctx, s)
	codes := NewGetMyPermCodesLogic(ctx, s)
	m := &adminpb.GetMyMenusRequest{Actor: actor}
	p := &adminpb.GetMyPermCodesRequest{Actor: actor}
	list, err := menus.GetMyMenus(m)
	if err != nil || list.GetList() == nil || len(list.List) != 0 {
		t.Fatalf("无角色应返回空菜单，结果 %v，错误 %v", list, err)
	}
	perms, err := codes.GetMyPermCodes(p)
	if err != nil || perms.GetCodes() == nil || len(perms.Codes) != 0 {
		t.Fatalf("无角色应返回空权限码，结果 %v，错误 %v", perms, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	expired, stop := context.WithDeadline(ctx, time.Time{})
	defer stop()
	for _, tc := range []struct {
		ctx   context.Context
		actor *adminpb.Actor
		want  uint32
	}{
		{canceled, actor, xerr.REQUEST_CANCELED},
		{expired, actor, xerr.REQUEST_TIMEOUT},
		{ctx, &adminpb.Actor{UserId: 13}, xerr.DB_ERROR},
	} {
		m.Actor, p.Actor = tc.actor, tc.actor
		if list, err := NewGetMyMenusLogic(tc.ctx, s).GetMyMenus(m); list != nil || !isMenuReadError(err, tc.want) {
			t.Errorf("菜单读取失败，期望错误码 %d，实际 %v", tc.want, err)
		}
		if perms, err := NewGetMyPermCodesLogic(tc.ctx, s).GetMyPermCodes(p); perms != nil || !isMenuReadError(err, tc.want) {
			t.Errorf("按钮权限读取失败，期望错误码 %d，实际 %v", tc.want, err)
		}
	}
}

func isMenuReadError(err error, want uint32) bool {
	ce, ok := xerr.AsCodeError(err)
	return ok && ce.GetErrCode() == want
}
