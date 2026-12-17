// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ai

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
)

type GrantRolesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGrantRolesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GrantRolesLogic {
	return &GrantRolesLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GrantRolesLogic) GrantRoles(req *types.AiGrantReq) (resp *types.EmptyResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	_, err = l.svcCtx.AiRpc.GrantRoles(l.ctx, &aipb.GrantRequest{Actor: actor, Id: req.Id, Version: req.Version, RoleIds: req.RoleIds})
	if err != nil {
		return nil, err
	}
	return &types.EmptyResp{}, nil
}
