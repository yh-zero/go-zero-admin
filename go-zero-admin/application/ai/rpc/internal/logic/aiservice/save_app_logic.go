package aiservicelogic

import (
	"context"
	"errors"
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
	conn, err := resolveConnection(l.ctx, l.svcCtx, in.ConnectionName, in.ConnectionId, in.ConnectionVersion)
	if err != nil {
		// 即使上游连接被停用，也允许单独撤下原应用，不能借此修改目标或表单。
		if in.Id > 0 && !in.Enabled && !in.SyncFields && !in.ReplaceConstants && len(in.Constants) == 0 && in.ConnectionId == 0 && in.ConnectionVersion == 0 {
			if err := l.svcCtx.Store.Disable(l.ctx, model.AiApp{Id: in.Id, Version: in.Version, Name: name, ConnectionName: in.ConnectionName, Kind: in.Kind, ExternalId: in.ExternalId}); err != nil {
				return nil, storeError(l.ctx, err)
			}
			return &aipb.SaveAppResponse{Id: in.Id}, nil
		}
		return nil, err
	}
	a := model.AiApp{Id: in.Id, Version: in.Version, Name: name, ConnectionName: in.ConnectionName, ConnectionId: conn.Id, Platform: conn.Platform, Kind: in.Kind, ExternalId: in.ExternalId}
	if !validApp(a, conn) {
		return nil, invalid()
	}
	if in.Enabled {
		a.Enabled = 1
	}
	if err := l.configureInputs(&a, conn, in); err != nil {
		// 同步期间轮换密钥可能使旧请求直接失败，无法进入保存事务复核。
		if in.SyncFields && in.ConnectionId > 0 && conn.Platform == "dify" {
			current, checkErr := l.svcCtx.Store.ConnectionCurrent(l.ctx, conn.Id, conn.Version)
			if checkErr == nil && !current {
				return nil, staleConnection()
			}
		}
		return nil, err
	}
	id, err := l.svcCtx.Store.Save(l.ctx, a, conn.Version)
	if errors.Is(err, model.ErrConnectionChanged) {
		return nil, staleConnection()
	}
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	return &aipb.SaveAppResponse{Id: id}, nil
}
