// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ai

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/pkg/xerr"
)

type ListThreadsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListThreadsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListThreadsLogic {
	return &ListThreadsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListThreadsLogic) ListThreads(req *types.AiThreadsReq) (resp *types.AiThreadsResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	if (req.BeforeUpdatedAt == nil) != (req.BeforeId == nil) || req.BeforeId != nil && req.Page > 1 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	out, err := l.svcCtx.AiRpc.ListThreads(l.ctx, &aipb.ThreadsRequest{
		Actor: actor, Page: req.Page, PageSize: req.PageSize, Keyword: req.Keyword,
		BeforeUpdatedAt: req.BeforeUpdatedAt, BeforeId: req.BeforeId,
	})
	if err != nil {
		return nil, err
	}
	return &types.AiThreadsResp{List: mapList(out.List, mapThread), Total: out.Total, HasMore: out.HasMore}, nil
}
