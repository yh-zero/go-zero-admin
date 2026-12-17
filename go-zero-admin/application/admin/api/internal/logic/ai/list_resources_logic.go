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

type ListResourcesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListResourcesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListResourcesLogic {
	return &ListResourcesLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListResourcesLogic) ListResources(req *types.AiResourcesReq) (resp *types.AiResourcesResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.ListResources(l.ctx, &aipb.ResourcesRequest{Actor: actor, ConnectionName: req.ConnectionName, Kind: req.Kind, Page: req.Page, PageSize: req.PageSize})
	if err != nil {
		return nil, err
	}
	return &types.AiResourcesResp{ConnectionId: out.ConnectionId, ConnectionVersion: out.ConnectionVersion, Protocol: out.Protocol, HasMore: out.HasMore, List: mapList(out.List, func(r *aipb.Resource) types.AiResource {
		return types.AiResource{Id: r.Id, Name: r.Name, Kind: r.Kind, Fields: mapList(r.Fields, mapField)}
	})}, nil
}
