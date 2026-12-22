package authservicelogic

import (
	"context"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/logic/securityevent"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListMySecurityEventsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListMySecurityEventsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListMySecurityEventsLogic {
	return &ListMySecurityEventsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListMySecurityEventsLogic) ListMySecurityEvents(in *adminpb.ListMySecurityEventsRequest) (*adminpb.ListSecurityEventsResponse, error) {
	if in.Actor == nil || in.Actor.UserId <= 0 {
		return nil, xerr.NewErrCode(xerr.TOKEN_EXPIRE_ERROR)
	}
	return securityevent.List(l.ctx, l.svcCtx.SysAuditLogModel, in.Actor.UserId, in.Action, in.Page.GetPage(), in.Page.GetPageSize())
}
