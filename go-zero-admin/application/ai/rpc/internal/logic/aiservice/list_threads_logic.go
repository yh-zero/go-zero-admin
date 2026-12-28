package aiservicelogic

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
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
	if !validText(in.Keyword, 120) || (in.BeforeId == nil) != (in.BeforeUpdatedAt == nil) {
		return nil, invalid()
	}
	// 北京时间 9999-12-31 23:59:59 是部署时区下 DATETIME 可表示的上限。
	const maxUpdatedAt = 253402271999
	if in.BeforeId != nil && (in.Page > 1 || *in.BeforeId < 1 || *in.BeforeUpdatedAt < 1 || *in.BeforeUpdatedAt > maxUpdatedAt) {
		return nil, invalid()
	}
	rows, err := l.svcCtx.Store.Threads(l.ctx, scope, strings.TrimSpace(in.Keyword), model.ChatPage{
		Offset: offset, Limit: limit, BeforeUpdatedAt: in.GetBeforeUpdatedAt(), BeforeId: in.GetBeforeId(),
	})
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out := &aipb.ThreadsResponse{Total: rows.Total, HasMore: rows.HasMore}
	for _, t := range rows.List {
		out.List = append(out.List, threadInfo(t))
	}
	return out, nil
}
