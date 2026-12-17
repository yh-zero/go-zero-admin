// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ai

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"google.golang.org/grpc"
)

type GetWorkspaceLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetWorkspaceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetWorkspaceLogic {
	return &GetWorkspaceLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetWorkspaceLogic) GetWorkspace() (resp *types.AiWorkspaceResp, err error) {
	actor, err := actorForAi(l.ctx, l.svcCtx)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.GetWorkspace(l.ctx, actor, grpc.MaxCallRecvMsgSize(16<<20))
	if err != nil {
		return nil, err
	}
	return &types.AiWorkspaceResp{List: mapList(out.List, mapApp)}, nil
}
