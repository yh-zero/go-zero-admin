package userservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/logic/securityevent"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type UnlockUserLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewUnlockUserLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UnlockUserLogic {
	return &UnlockUserLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *UnlockUserLogic) UnlockUser(in *adminpb.UserSecurityActionRequest) (*adminpb.NoDataResponse, error) {
	if in.UserId <= 0 || in.GetActor().GetUserId() <= 0 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	user, err := l.svcCtx.SysUserModel.FindCurrent(l.ctx, uint64(in.UserId))
	if err != nil {
		return nil, userMutationError(err)
	}
	err = l.svcCtx.SysUserModel.UnlockLogin(l.ctx, in.UserId, model.UserActor{UserId: in.GetActor().GetUserId(), DeptId: in.GetActor().GetDeptId()})
	if err != nil {
		return nil, userMutationError(err)
	}
	securityevent.Submit(l.svcCtx.SecurityEvents, securityevent.Event{
		UserID: in.UserId, DeptID: &in.Actor.DeptId, Username: user.Username, Action: securityevent.ActionAdminUnlock,
		Method: "POST", Path: "/v1/sys/user/:id/security/unlock", IP: in.GetActor().GetIp(), UserAgent: in.GetActor().GetUserAgent(),
		Detail: "管理员解除登录锁定", Result: 1,
	})
	return &adminpb.NoDataResponse{}, nil
}
