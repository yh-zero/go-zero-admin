// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package user

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListUserSecurityEventsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListUserSecurityEventsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListUserSecurityEventsLogic {
	return &ListUserSecurityEventsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListUserSecurityEventsLogic) ListUserSecurityEvents(req *types.ListUserSecurityEventsReq) (resp *types.ListUserSecurityEventsResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	rpcResp, err := l.svcCtx.UserRpc.ListUserSecurityEvents(l.ctx, &adminpb.ListUserSecurityEventsRequest{
		Actor: middleware.ActorFromContext(l.ctx), UserId: req.Id, Action: req.Action,
		Page: &adminpb.PageRequest{Page: req.Page, PageSize: req.PageSize},
	})
	if err != nil {
		return nil, err
	}
	list := make([]*types.SecurityEventInfo, 0, len(rpcResp.List))
	for _, item := range rpcResp.List {
		list = append(list, &types.SecurityEventInfo{
			Id: item.Id, Action: item.Action, Result: item.Result, Ip: item.Ip,
			UserAgent: item.UserAgent, Detail: item.Detail, CreatedAt: item.CreatedAt,
		})
	}
	return &types.ListUserSecurityEventsResp{List: list, Total: rpcResp.Page.GetTotal(), AbnormalCount: rpcResp.AbnormalCount}, nil
}
