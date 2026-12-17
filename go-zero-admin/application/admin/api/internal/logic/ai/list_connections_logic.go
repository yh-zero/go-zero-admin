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

type ListConnectionsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListConnectionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListConnectionsLogic {
	return &ListConnectionsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListConnectionsLogic) ListConnections() (resp *types.AiConnectionsResp, err error) {
	actor, err := actorForAi(l.ctx, l.svcCtx)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.ListConnections(l.ctx, actor)
	if err != nil {
		return nil, err
	}
	return &types.AiConnectionsResp{Editable: out.Editable, AllowedBases: append([]string{}, out.AllowedBases...), List: mapList(out.List, func(c *aipb.ConnectionInfo) types.AiConnectionInfo {
		return types.AiConnectionInfo{AiConnection: types.AiConnection{Name: c.Name, Platform: c.Platform}, Id: c.Id, BaseUrl: c.BaseUrl, Protocol: c.Protocol, Enabled: c.Enabled, Version: c.Version}
	})}, nil
}
