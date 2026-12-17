package aiservicelogic

import (
	"context"
	"slices"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type ListAppsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListAppsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListAppsLogic {
	return &ListAppsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListAppsLogic) ListApps(in *aipb.AppsRequest) (*aipb.AppsResponse, error) {
	scope, err := authorize(l.ctx, l.svcCtx, in.Actor, "GET", "/apps")
	if err != nil {
		return nil, err
	}
	offset, limit, err := pageBounds(in.Page, in.PageSize)
	if err != nil {
		return nil, err
	}
	if !validText(in.Keyword, 80) || !slices.Contains([]string{"", "dify", "ragflow"}, in.Platform) || !slices.Contains([]string{"", "true", "false"}, in.Enabled) {
		return nil, invalid()
	}
	rows, grants, total, err := l.svcCtx.Store.Apps(l.ctx, model.AppFilter{Keyword: strings.TrimSpace(in.Keyword), Platform: in.Platform, Enabled: in.Enabled, Offset: offset, Limit: limit})
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	roles := make(map[int64][]int64)
	for _, g := range grants {
		roles[g.AppId] = append(roles[g.AppId], g.RoleId)
	}
	out := &aipb.AppsResponse{Total: total}
	for _, a := range rows {
		item, err := appInfo(a, scope.Admin)
		if err != nil {
			return nil, storeError(l.ctx, err)
		}
		item.ConnectionName = a.ConnectionName
		item.ExternalId = a.ExternalId
		item.Enabled = a.Enabled == 1
		item.RoleIds = roles[a.Id]
		out.List = append(out.List, item)
	}
	return out, nil
}
