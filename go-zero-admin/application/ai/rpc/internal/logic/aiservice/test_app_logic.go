package aiservicelogic

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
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

func (l *TestAppLogic) TestApp(in *aipb.AppRequest) (*aipb.EmptyResponse, error) {
	err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, "POST", "/apps/:id/test")
	if err != nil {
		return nil, err
	}
	if in.Id < 1 {
		return nil, invalid()
	}
	a, err := l.svcCtx.Store.App(l.ctx, in.Id)
	if err != nil {
		return nil, storeError(l.ctx, err)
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
	return &aipb.EmptyResponse{}, nil
}
