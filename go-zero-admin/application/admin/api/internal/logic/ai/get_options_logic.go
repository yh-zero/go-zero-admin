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

type GetOptionsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetOptionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOptionsLogic {
	return &GetOptionsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetOptionsLogic) GetOptions() (resp *types.AiOptionsResp, err error) {
	actor, err := actorForAi(l.ctx, l.svcCtx)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.GetOptions(l.ctx, actor)
	if err != nil {
		return nil, err
	}
	return &types.AiOptionsResp{Roles: mapList(out.Roles, mapOption), Connections: mapList(out.Connections, func(c *aipb.Connection) types.AiConnection {
		return types.AiConnection{Name: c.Name, Platform: c.Platform}
	})}, nil
}
