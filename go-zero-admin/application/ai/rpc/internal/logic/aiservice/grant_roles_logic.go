package aiservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type GrantRolesLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGrantRolesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GrantRolesLogic {
	return &GrantRolesLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GrantRolesLogic) GrantRoles(in *aipb.GrantRequest) (*aipb.EmptyResponse, error) {
	err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, "PUT", "/apps/:id/roles")
	if err != nil {
		return nil, err
	}
	if in.Id < 1 || in.Version < 1 || len(in.RoleIds) > 500 {
		return nil, invalid()
	}
	seen := map[int64]bool{}
	for _, id := range in.RoleIds {
		if id < 1 || seen[id] {
			return nil, invalid()
		}
		seen[id] = true
	}
	if err := l.svcCtx.Store.Grant(l.ctx, in.Id, in.Version, in.RoleIds); err != nil {
		return nil, storeError(l.ctx, err)
	}
	return &aipb.EmptyResponse{}, nil
}
