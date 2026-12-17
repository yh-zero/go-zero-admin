package aiservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type GetWorkspaceLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetWorkspaceLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetWorkspaceLogic {
	return &GetWorkspaceLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetWorkspaceLogic) GetWorkspace(in *aipb.Actor) (*aipb.AppsResponse, error) {
	scope, err := authorize(l.ctx, l.svcCtx, in, "GET", "/workspace")
	if err != nil {
		return nil, err
	}
	apps, err := l.svcCtx.Store.Workspace(l.ctx, scope)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out := &aipb.AppsResponse{}
	for _, a := range apps {
		if a.ConnectionId == 0 {
			if conn, ok := l.svcCtx.Connections[a.ConnectionName]; !ok || conn.Platform != a.Platform {
				continue
			}
		} else if !l.svcCtx.Allowed(a.ConnectionName, a.BaseUrl) || a.Protocol == "auto" {
			continue
		}
		item, err := appInfo(a.AiApp, false)
		if err != nil {
			return nil, storeError(l.ctx, err)
		}
		out.List = append(out.List, item)
	}
	out.Total = int64(len(out.List))
	return out, nil
}
