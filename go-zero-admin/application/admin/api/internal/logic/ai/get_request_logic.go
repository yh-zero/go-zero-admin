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

type GetRequestLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetRequestLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetRequestLogic {
	return &GetRequestLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetRequestLogic) GetRequest(req *types.AiRequestReq) (resp *types.AiMessageResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.GetRequest(l.ctx, &aipb.LookupRequest{Actor: actor, RequestId: req.RequestId})
	if err != nil {
		return nil, err
	}
	return &types.AiMessageResp{Message: MapMessage(out)}, nil
}
