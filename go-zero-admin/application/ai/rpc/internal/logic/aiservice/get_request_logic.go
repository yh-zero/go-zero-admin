package aiservicelogic

import (
	"context"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type GetRequestLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetRequestLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetRequestLogic {
	return &GetRequestLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetRequestLogic) GetRequest(in *aipb.LookupRequest) (*aipb.Message, error) {
	scope, err := authorize(l.ctx, l.svcCtx, in.Actor, "GET", "/requests/:request_id")
	if err != nil {
		return nil, err
	}
	if len(in.RequestId) != 36 || uuid.Validate(in.RequestId) != nil {
		return nil, invalid()
	}
	row, err := l.svcCtx.Store.Lookup(l.ctx, scope, in.RequestId)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	m, err := message(row)
	return m, storeError(l.ctx, err)
}
