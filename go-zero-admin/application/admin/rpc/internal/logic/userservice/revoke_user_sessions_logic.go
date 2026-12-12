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

type RevokeUserSessionsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewRevokeUserSessionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RevokeUserSessionsLogic {
	return &RevokeUserSessionsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *RevokeUserSessionsLogic) RevokeUserSessions(in *adminpb.UserSecurityActionRequest) (*adminpb.NoDataResponse, error) {
	if in.UserId <= 0 || in.GetActor().GetUserId() <= 0 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	actor := model.UserActor{UserId: in.GetActor().GetUserId(), DeptId: in.GetActor().GetDeptId()}
	user, err := l.svcCtx.SysUserModel.FindScopedUser(l.ctx, in.UserId, actor.WithAction("write", "POST", model.UserOperationPath(in.UserId, "/security/revoke-sessions")))
	if err != nil {
		return nil, userMutationError(err)
	}
	if err := l.svcCtx.Sessions.RevokeAll(l.ctx, in.UserId); err != nil {
		l.Errorf("revoke user sessions failed: %v", err)
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	securityevent.Submit(l.svcCtx.SecurityEvents, securityevent.Event{
		UserID: in.UserId, DeptID: &in.Actor.DeptId, Username: user.Username, Action: securityevent.ActionAdminForceLogout,
		Method: "POST", Path: "/v1/sys/user/:id/security/revoke-sessions", IP: in.GetActor().GetIp(), UserAgent: in.GetActor().GetUserAgent(),
		Detail: "管理员强制退出全部设备", Result: 1,
	})
	if l.svcCtx.NotificationModel != nil {
		if _, err := l.svcCtx.NotificationModel.Create(l.ctx, &adminpb.Actor{}, &model.NotificationRow{Title: "账号已被强制下线", Content: "管理员已退出你的全部设备，请重新登录。", Level: "warning", Link: "/sys/profile", AudienceType: "USER", AudienceId: in.UserId}); err != nil {
			l.Errorf("create force logout notification failed: %v", err)
		}
	}
	return &adminpb.NoDataResponse{}, nil
}
