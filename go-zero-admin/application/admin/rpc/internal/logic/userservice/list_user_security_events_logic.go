package userservicelogic

import (
	"context"
	"errors"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/logic/securityevent"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListUserSecurityEventsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListUserSecurityEventsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListUserSecurityEventsLogic {
	return &ListUserSecurityEventsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListUserSecurityEventsLogic) ListUserSecurityEvents(in *adminpb.ListUserSecurityEventsRequest) (*adminpb.ListSecurityEventsResponse, error) {
	if in.UserId <= 0 || in.GetActor().GetUserId() <= 0 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	actor := model.UserActor{UserId: in.GetActor().GetUserId(), DeptId: in.GetActor().GetDeptId()}
	if _, err := l.svcCtx.SysUserModel.FindScopedUser(l.ctx, in.UserId, actor.WithAction("read", "GET", model.UserOperationPath(in.UserId, "/security-events"))); err != nil {
		return nil, userMutationError(err)
	}
	resp, err := securityevent.List(l.ctx, l.svcCtx.SysAuditLogModel, in.UserId, in.Action, in.Page.GetPage(), in.Page.GetPageSize())
	if errors.Is(err, securityevent.ErrInvalidFilter) {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	if err != nil {
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	return resp, nil
}
