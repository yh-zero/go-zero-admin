// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ai

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
)

type ListCallsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListCallsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListCallsLogic {
	return &ListCallsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListCallsLogic) ListCalls(req *types.AiCallsReq) (resp *types.AiCallsResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.ListCalls(l.ctx, &aipb.CallsRequest{Actor: actor, Page: req.Page, PageSize: req.PageSize, Days: req.Days, Keyword: req.Keyword, AppId: req.AppId, DeptId: req.DeptId, Status: req.Status, RequestId: req.RequestId})
	if err != nil {
		return nil, err
	}
	return &types.AiCallsResp{Total: out.Total, Summary: types.AiSummary{Succeeded: out.Succeeded, AvgLatencyMs: out.AvgLatencyMs, Tokens: out.Tokens, UnknownTokens: out.UnknownTokens}, Apps: mapList(out.Apps, mapOption), Departments: mapList(out.Departments, mapOption),
		List: mapList(out.List, func(c *aipb.Call) types.AiCall {
			return types.AiCall{Id: c.Id, RequestId: c.RequestId, ThreadId: c.ThreadId, AppId: c.AppId, AppName: c.AppName, Platform: c.Platform, Username: c.Username, DeptName: c.DeptName, Status: c.Status, LatencyMs: c.LatencyMs, Tokens: c.Tokens, ErrorCode: c.ErrorCode, CreatedAt: c.CreatedAt}
		})}, nil
}
