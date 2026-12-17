package aiservicelogic

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type ListThreadsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListThreadsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListThreadsLogic {
	return &ListThreadsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListThreadsLogic) ListThreads(in *aipb.ThreadsRequest) (*aipb.ThreadsResponse, error) {
	scope, err := authorize(l.ctx, l.svcCtx, in.Actor, "GET", "/threads")
	if err != nil {
		return nil, err
	}
	offset, limit, err := pageBounds(in.Page, in.PageSize)
	if err != nil {
		return nil, err
	}
	if !validText(in.Keyword, 120) {
		return nil, invalid()
	}
	rows, total, err := l.svcCtx.Store.Threads(l.ctx, scope, strings.TrimSpace(in.Keyword), offset, limit)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out := &aipb.ThreadsResponse{Total: total}
	for _, t := range rows {
		out.List = append(out.List, threadInfo(t))
	}
	return out, nil
}
