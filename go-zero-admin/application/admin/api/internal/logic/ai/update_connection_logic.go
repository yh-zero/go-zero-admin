// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ai

import (
	"context"
	"go-zero-admin/application/ai/rpc/aipb"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateConnectionLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateConnectionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateConnectionLogic {
	return &UpdateConnectionLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateConnectionLogic) UpdateConnection(req *types.AiUpdateConnectionReq) (resp *types.EmptyResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	_, err = l.svcCtx.AiRpc.SaveConnection(l.ctx, &aipb.SaveConnectionRequest{Actor: actor, Id: req.Id, Version: req.Version, Protocol: req.Protocol, ApiKey: req.ApiKey, Enabled: req.Enabled})
	if err != nil {
		return nil, err
	}
	return &types.EmptyResp{}, nil
}
