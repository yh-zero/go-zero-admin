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

type DeleteConnectionLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewDeleteConnectionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteConnectionLogic {
	return &DeleteConnectionLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *DeleteConnectionLogic) DeleteConnection(req *types.AiDeleteAppReq) (resp *types.EmptyResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	_, err = l.svcCtx.AiRpc.DeleteConnection(l.ctx, &aipb.AppRequest{Actor: actor, Id: req.Id, Version: req.Version})
	if err != nil {
		return nil, err
	}
	return &types.EmptyResp{}, nil
}
