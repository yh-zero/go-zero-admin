package aiservicelogic

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type ListCallsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListCallsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListCallsLogic {
	return &ListCallsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListCallsLogic) ListCalls(in *aipb.CallsRequest) (*aipb.CallsResponse, error) {
	scope, err := authorize(l.ctx, l.svcCtx, in.Actor, "GET", "/calls")
	if err != nil {
		return nil, err
	}
	offset, limit, err := pageBounds(in.Page, in.PageSize)
	if err != nil {
		return nil, err
	}
	if in.RequestId != "" && (len(in.RequestId) != 36 || uuid.Validate(in.RequestId) != nil) {
		return nil, invalid()
	}
	if !slices.Contains([]int64{1, 7, 30}, in.Days) || in.AppId < 0 || in.DeptId < 0 || !validText(in.Keyword, 64) ||
		!slices.Contains([]string{"", "running", "succeeded", "failed", "timeout", "cancelled", "unknown"}, in.Status) {
		return nil, invalid()
	}
	dept := in.DeptId
	if !scope.Admin {
		if dept != 0 && dept != scope.DeptId {
			return nil, denied()
		}
		dept = scope.DeptId
	}
	rows, err := l.svcCtx.Store.Calls(l.ctx, model.CallFilter{Offset: offset, Limit: limit, Days: in.Days, Keyword: strings.TrimSpace(in.Keyword), AppId: in.AppId, DeptId: dept, Status: in.Status, RequestId: in.RequestId, AllDepartments: scope.Admin})
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	s := rows.Summary
	out := &aipb.CallsResponse{Total: s.Total, Succeeded: s.Succeeded, AvgLatencyMs: s.AvgLatencyMs, Tokens: s.Tokens, UnknownTokens: s.UnknownTokens, Apps: options(rows.Apps), Departments: options(rows.Departments)}
	for _, c := range rows.List {
		out.List = append(out.List, &aipb.Call{Id: c.Id, ThreadId: c.ThreadId, RequestId: c.RequestId, AppId: c.AppId, AppName: c.AppName, Platform: c.Platform, Username: c.Username, DeptName: c.DeptName, Status: c.Status, LatencyMs: c.LatencyMs, Tokens: tokens(c.Tokens), ErrorCode: c.ErrorCode, CreatedAt: c.CreatedAt})
	}
	return out, nil
}
