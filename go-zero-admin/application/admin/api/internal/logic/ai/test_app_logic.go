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

type TestAppLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewTestAppLogic(ctx context.Context, svcCtx *svc.ServiceContext) *TestAppLogic {
	return &TestAppLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *TestAppLogic) TestApp(req *types.AiIdReq) (resp *types.AiTestResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	out, err := l.svcCtx.AiRpc.TestApp(l.ctx, &aipb.AppRequest{Actor: actor, Id: req.Id,
		Diagnose: req.Diagnose, UserId: req.UserId, DeptId: req.DeptId})
	if err != nil {
		return nil, err
	}
	return &types.AiTestResp{Enabled: out.Enabled, Protocol: out.Protocol, Connection: out.Connection, Schema: out.Schema, Granted: out.Granted,
		MemberChecked: out.MemberChecked, Menu: out.Menu, Workspace: out.Workspace, Stream: out.Stream, Visible: out.Visible}, nil
}
