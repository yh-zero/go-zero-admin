package aiservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type DeleteAppLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewDeleteAppLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DeleteAppLogic {
	return &DeleteAppLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *DeleteAppLogic) DeleteApp(in *aipb.AppRequest) (*aipb.EmptyResponse, error) {
	err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, "DELETE", "/apps/:id")
	if err != nil {
		return nil, err
	}
	if in.Id < 1 || in.Version < 1 {
		return nil, invalid()
	}
	if err := l.svcCtx.Store.Delete(l.ctx, in.Id, in.Version); err != nil {
		return nil, storeError(l.ctx, err)
	}
	return &aipb.EmptyResponse{}, nil
}
