package aiservicelogic

import (
	"context"
	"errors"
	"go-zero-admin/application/ai/rpc/internal/model"

	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type DeleteConnectionLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteConnectionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteConnectionLogic {
	return &DeleteConnectionLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DeleteConnectionLogic) DeleteConnection(in *aipb.AppRequest) (*aipb.EmptyResponse, error) {
	if err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, "DELETE", "/connections/:id"); err != nil {
		return nil, err
	}
	if in.Id < 1 || in.Version < 1 {
		return nil, invalid()
	}
	if !l.svcCtx.Editable() {
		return nil, unavailable()
	}
	if err := l.svcCtx.Store.DeleteConnection(l.ctx, in.Id, in.Version); err != nil {
		if errors.Is(err, model.ErrConflict) {
			return nil, connectionConflict()
		}
		return nil, storeError(l.ctx, err)
	}
	l.svcCtx.Forget(in.Id)
	return &aipb.EmptyResponse{}, nil
}
