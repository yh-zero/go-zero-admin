package svc

import (
	"context"
	"errors"
	"fmt"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
)

// RequireOperation 以调用方传入的可信身份复核当前部门和策略版本。路径与动词由 RPC 实现指定。
func (s *ServiceContext) RequireOperation(ctx context.Context, actor *adminpb.Actor, path, method string) error {
	uid, dept := actor.GetUserId(), actor.GetDeptId()
	denied := xerr.NewErrCode(xerr.PERMISSION_DENIED)
	if uid <= 0 || dept < 0 {
		return denied
	}
	// 可信身份中的 0 也可能来自主部门失效且无备选，按默认规则复核后再比对。
	var selected *int64
	if dept > 0 {
		selected = &dept
	}
	row, err := s.SysUserModel.ResolveAccessContext(ctx, uid, selected)
	if errors.Is(err, model.ErrNotFound) {
		return denied
	}
	if err != nil || row == nil || row.Revision <= 0 {
		return xerr.NewDBError(err)
	}
	if row.Status != 1 || row.ResolvedDeptID == nil || *row.ResolvedDeptID != dept {
		return denied
	}
	revision, _ := s.PolicySnapshot()
	if revision < row.Revision {
		if err = s.refreshPolicies(ctx); err != nil {
			return xerr.NewDBError(err)
		}
	}
	// 装载期间策略可能已前进。禁止将旧身份与另一版策略拼接。
	s.policyRefresh.Lock()
	defer s.policyRefresh.Unlock()
	state := s.policyState.Load()
	if state == nil || state.revision != row.Revision {
		return denied
	}
	ok, err := s.Enforcer.Enforce(fmt.Sprintf("user:%d", uid), fmt.Sprintf("dept:%d", dept), path, method)
	if err != nil {
		return xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	if !ok {
		return denied
	}
	return nil
}
