// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package auth

import (
	"context"
	"go-zero-admin/pkg/xerr"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type LogoutLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewLogoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LogoutLogic {
	return &LogoutLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *LogoutLogic) Logout(req *types.LogoutReq) (resp *types.EmptyResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	token, _ := l.ctx.Value(middleware.CtxKeyAccessToken).(string)
	input := &adminpb.LogoutRequest{AccessToken: token, AllDevices: req.AllDevices}
	if deptID, ok := l.ctx.Value(middleware.CtxKeyDeptId).(int64); ok {
		input.DeptId = &deptID
	}
	_, err = l.svcCtx.AuthRpc.Logout(l.ctx, input)
	if err != nil {
		return nil, err
	}
	return &types.EmptyResp{}, nil
}
