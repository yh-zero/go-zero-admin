// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ai

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"google.golang.org/grpc"
)

type ListAppsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListAppsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListAppsLogic {
	return &ListAppsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListAppsLogic) ListApps(req *types.AiAppsReq) (resp *types.AiAppsResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.ListApps(l.ctx, &aipb.AppsRequest{Actor: actor, Page: req.Page, PageSize: req.PageSize, Keyword: req.Keyword, Platform: req.Platform, Enabled: req.Enabled}, grpc.MaxCallRecvMsgSize(8<<20))
	if err != nil {
		return nil, err
	}
	return &types.AiAppsResp{Total: out.Total, List: mapList(out.List, func(a *aipb.App) types.AiAppConfig {
		constants := a.Constants
		if constants == nil {
			constants = map[string]string{}
		}
		return types.AiAppConfig{AiApp: mapApp(a), ConnectionName: a.ConnectionName, ExternalId: a.ExternalId, Enabled: a.Enabled, RoleIds: append([]int64{}, a.RoleIds...), Constants: constants}
	})}, nil
}
