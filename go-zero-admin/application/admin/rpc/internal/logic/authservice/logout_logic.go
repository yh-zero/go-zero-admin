package authservicelogic

import (
	"context"

	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/logic/securityevent"
	"go-zero-admin/application/admin/rpc/internal/svc"
)

type LogoutLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewLogoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LogoutLogic {
	return &LogoutLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *LogoutLogic) Logout(in *adminpb.LogoutRequest) (*adminpb.NoDataResponse, error) {
	claims, err := jwtx.ParseAccessToken(l.svcCtx.Config.JwtAuth.AccessSecret, in.AccessToken)
	if err != nil {
		return nil, xerr.NewErrCode(xerr.TOKEN_EXPIRE_ERROR)
	}
	session, err := l.svcCtx.Sessions.Validate(l.ctx, claims.SessionId, claims.UserID, claims.ID)
	if err != nil {
		return nil, sessionError(err)
	}
	action := securityevent.ActionDeviceRevoked
	detail := "退出当前设备"
	if in.AllDevices {
		action = securityevent.ActionLogoutAll
		detail = "退出全部设备"
		err = l.svcCtx.Sessions.RevokeAll(l.ctx, claims.UserID)
	} else {
		err = l.svcCtx.Sessions.Revoke(l.ctx, claims.UserID, claims.SessionId)
	}
	if err != nil {
		return nil, sessionError(err)
	}
	securityevent.Submit(l.svcCtx.SecurityEvents, securityevent.Event{
		UserID: claims.UserID, DeptID: in.DeptId, Username: session.Username, Action: action, Method: "POST", Path: "/v1/sys/auth/logout",
		IP: session.Ip, UserAgent: session.UserAgent, Detail: detail, Result: 1,
	})
	return &adminpb.NoDataResponse{}, nil
}
