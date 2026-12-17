package aiservicelogic

import (
	"context"
	"sort"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type GetOptionsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetOptionsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetOptionsLogic {
	return &GetOptionsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetOptionsLogic) GetOptions(in *aipb.Actor) (*aipb.OptionsResponse, error) {
	_, err := authorize(l.ctx, l.svcCtx, in, "GET", "/options")
	if err != nil {
		return nil, err
	}
	roles, err := l.svcCtx.Store.Roles(l.ctx)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out := &aipb.OptionsResponse{Roles: options(roles)}
	for name, c := range l.svcCtx.Connections {
		out.Connections = append(out.Connections, &aipb.Connection{Name: name, Platform: c.Platform})
	}
	if l.svcCtx.Editable() {
		rows, err := l.svcCtx.Store.Connections(l.ctx)
		if err != nil {
			return nil, storeError(l.ctx, err)
		}
		for _, c := range rows {
			if c.Enabled == 1 && c.Protocol != "auto" && l.svcCtx.Allowed(c.Name, c.BaseUrl) {
				out.Connections = append(out.Connections, &aipb.Connection{Name: c.Name, Platform: c.Platform})
			}
		}
	}
	sort.Slice(out.Connections, func(i, j int) bool { return out.Connections[i].Name < out.Connections[j].Name })
	return out, nil
}
