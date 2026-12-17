package aiservicelogic

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
)

type SaveAppLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSaveAppLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveAppLogic {
	return &SaveAppLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *SaveAppLogic) SaveApp(in *aipb.SaveAppRequest) (*aipb.SaveAppResponse, error) {
	method, path := "POST", "/apps"
	if in.Id > 0 {
		method, path = "PUT", "/apps/:id"
	}
	if err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, method, path); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if in.Id < 0 || in.Version < 0 || (in.Id == 0) != (in.Version == 0) || name == "" || !validText(in.Name, 80) {
		return nil, invalid()
	}
	conn, ok := l.svcCtx.Connections[in.ConnectionName]
	if !ok {
		return nil, unavailable()
	}
	a := model.AiApp{Id: in.Id, Version: in.Version, Name: name, ConnectionName: in.ConnectionName, Platform: conn.Platform, Kind: in.Kind, ExternalId: in.ExternalId}
	if !validApp(a, conn) {
		return nil, invalid()
	}
	if in.Enabled {
		a.Enabled = 1
	}
	id, err := l.svcCtx.Store.Save(l.ctx, a)
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	return &aipb.SaveAppResponse{Id: id}, nil
}
