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

type CreateConnectionLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewCreateConnectionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateConnectionLogic {
	return &CreateConnectionLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *CreateConnectionLogic) CreateConnection(req *types.AiCreateConnectionReq) (resp *types.EmptyResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	_, err = l.svcCtx.AiRpc.SaveConnection(l.ctx, &aipb.SaveConnectionRequest{Actor: actor, Name: req.Name, Platform: req.Platform, BaseUrl: req.BaseUrl, Protocol: req.Protocol, ApiKey: req.ApiKey, Enabled: req.Enabled})
	if err != nil {
		return nil, err
	}
	return &types.EmptyResp{}, nil
}
