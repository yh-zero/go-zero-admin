package aiservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type GetThreadLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetThreadLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetThreadLogic {
	return &GetThreadLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetThreadLogic) GetThread(in *aipb.ThreadRequest) (*aipb.ThreadResponse, error) {
	scope, err := authorize(l.ctx, l.svcCtx, in.Actor, "GET", "/threads/:id")
	if err != nil {
		return nil, err
	}
	offset, limit, err := pageBounds(in.Page, in.PageSize)
	if err != nil {
		return nil, err
	}
	if in.Id < 1 || in.BeforeId != nil && (in.Page > 1 || *in.BeforeId < 1) {
		return nil, invalid()
	}
	t, rows, err := l.svcCtx.Store.History(l.ctx, scope, in.Id, model.ChatPage{
		Offset: offset, Limit: limit, BeforeId: in.GetBeforeId(),
	})
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out := &aipb.ThreadResponse{Thread: threadInfo(t), Total: rows.Total, HasMore: rows.HasMore}
	for i := len(rows.List) - 1; i >= 0; i-- {
		m, err := message(rows.List[i])
		if err != nil {
			return nil, storeError(l.ctx, err)
		}
		out.List = append(out.List, m)
	}
	return out, nil
}
