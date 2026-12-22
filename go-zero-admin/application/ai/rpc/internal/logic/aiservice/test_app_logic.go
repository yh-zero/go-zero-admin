package aiservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/application/ai/rpc/internal/upstream"
	"go-zero-admin/pkg/xerr"
)

type TestAppLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewTestAppLogic(ctx context.Context, svcCtx *svc.ServiceContext) *TestAppLogic {
	return &TestAppLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *TestAppLogic) TestApp(in *aipb.AppRequest) (*aipb.TestAppResponse, error) {
	err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, "POST", "/apps/:id/test")
	if err != nil {
		return nil, err
	}
	if in.Id < 1 || in.UserId < 0 || in.GetDeptId() < 0 ||
		(in.UserId > 0) != (in.DeptId != nil) || (!in.Diagnose && in.UserId > 0) {
		return nil, invalid()
	}
	a, err := l.svcCtx.Store.App(l.ctx, in.Id)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	if in.Diagnose {
		return l.diagnose(in, a)
	}
	conn, err := connection(l.ctx, l.svcCtx, a.ConnectionName)
	if err != nil {
		return nil, err
	}
	if !validApp(a, conn) {
		return nil, unavailable()
	}
	if err := conn.Client.Test(l.ctx, upstream.App{Kind: a.Kind, ExternalId: a.ExternalId}); err != nil {
		return nil, xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "连接测试失败，请检查地址、密钥及应用类型")
	}
	return &aipb.TestAppResponse{Enabled: a.Enabled == 1, Protocol: conn.Protocol, Connection: "ok", Schema: "none"}, nil
}

func (l *TestAppLogic) diagnose(in *aipb.AppRequest, a model.AiApp) (*aipb.TestAppResponse, error) {
	check, err := l.svcCtx.Store.CheckAccess(l.ctx, a.Id, in.UserId, in.GetDeptId())
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out := &aipb.TestAppResponse{Enabled: a.Enabled == 1, Connection: "connection", Schema: "none",
		Granted: check.Granted, MemberChecked: in.UserId > 0, Menu: check.Menu, Workspace: check.Workspace, Stream: check.Stream, Visible: check.Visible}
	conn, err := connection(l.ctx, l.svcCtx, a.ConnectionName)
	if err != nil {
		if ce, ok := xerr.AsCodeError(err); ok && ce.GetErrCode() == xerr.SERVICE_UNAVAILABLE {
			return out, nil
		}
		return nil, err
	}
	out.Protocol = conn.Protocol
	if !validApp(a, conn) {
		out.Connection = "protocol"
		return out, nil
	}
	cfg, err := readInputs(a)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	out.Schema, err = conn.Client.Diagnose(l.ctx, upstream.App{Kind: a.Kind, ExternalId: a.ExternalId}, cfg.Fields)
	out.Connection = "ok"
	if err != nil {
		out.Connection = upstream.ErrorCode(err)
	}
	return out, nil
}
