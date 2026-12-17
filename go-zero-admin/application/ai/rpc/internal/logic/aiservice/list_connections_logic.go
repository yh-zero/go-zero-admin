package aiservicelogic

import (
	"context"
	"sort"

	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListConnectionsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListConnectionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListConnectionsLogic {
	return &ListConnectionsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListConnectionsLogic) ListConnections(in *aipb.Actor) (*aipb.ConnectionsResponse, error) {
	if err := authorizeManagement(l.ctx, l.svcCtx, in, "GET", "/connections"); err != nil {
		return nil, err
	}
	rows, err := l.svcCtx.Store.Connections(l.ctx)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out := &aipb.ConnectionsResponse{Editable: l.svcCtx.Editable(), AllowedBases: l.svcCtx.AllowedBases}
	for name, c := range l.svcCtx.Connections {
		out.List = append(out.List, &aipb.ConnectionInfo{Name: name, Platform: c.Platform, BaseUrl: c.BaseUrl, Enabled: true, Protocol: c.Protocol})
	}
	for _, c := range rows {
		if _, conflict := l.svcCtx.Connections[c.Name]; conflict {
			return nil, connectionConflict()
		}
		out.List = append(out.List, &aipb.ConnectionInfo{Id: c.Id, Name: c.Name, Platform: c.Platform, BaseUrl: c.BaseUrl, Enabled: c.Enabled == 1, Protocol: c.Protocol, Version: c.Version})
	}
	sort.Slice(out.List, func(i, j int) bool { return out.List[i].Name < out.List[j].Name })
	return out, nil
}
