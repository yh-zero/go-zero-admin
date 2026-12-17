package aiservicelogic

import (
	"context"
	"errors"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
	"strings"
	"unicode"

	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type SaveConnectionLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSaveConnectionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SaveConnectionLogic {
	return &SaveConnectionLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *SaveConnectionLogic) SaveConnection(in *aipb.SaveConnectionRequest) (*aipb.EmptyResponse, error) {
	method, path := "POST", "/connections"
	if in.Id > 0 {
		method, path = "PUT", "/connections/:id"
	}
	if err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, method, path); err != nil {
		return nil, err
	}
	if !l.svcCtx.Editable() {
		return nil, unavailable()
	}
	if in.Id < 0 || in.Version < 0 || (in.Id == 0) != (in.Version == 0) || len(in.ApiKey) > 2048 || strings.IndexFunc(in.ApiKey, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, invalid()
	}
	var c model.AiConnection
	var err error
	if in.Id == 0 {
		if in.Name == "" || strings.TrimSpace(in.Name) != in.Name || !validText(in.Name, 64) || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 || in.ApiKey == "" {
			return nil, invalid()
		}
		if _, ok := l.svcCtx.Connections[in.Name]; ok {
			return nil, connectionConflict()
		}
		c = model.AiConnection{Name: in.Name, Platform: in.Platform, BaseUrl: strings.TrimRight(in.BaseUrl, "/")}
	} else {
		if in.Name != "" || in.BaseUrl != "" || in.Platform != "" {
			return nil, invalid()
		}
		c, err = l.svcCtx.Store.ConnectionById(l.ctx, in.Id)
		if err != nil {
			return nil, storeError(l.ctx, err)
		}
		if c.Version != in.Version {
			return nil, connectionConflict()
		}
	}
	key := in.ApiKey
	reset := key != "" || c.Protocol != in.Protocol
	if key == "" && reset {
		key, err = l.svcCtx.Open(c)
		if err != nil {
			return nil, unavailable()
		}
	}
	c.Enabled = 0
	if in.Enabled {
		c.Enabled = 1
	}
	if reset {
		c.Protocol = in.Protocol
		c.ApiKeyEncrypted, err = l.svcCtx.Seal(c, key)
		if err != nil {
			return nil, invalid()
		}
	} else if in.Enabled {
		if _, err := l.svcCtx.Open(c); err != nil {
			return nil, unavailable()
		}
	}
	if c.Id == 0 {
		err = l.svcCtx.Store.CreateConnection(l.ctx, c)
	} else {
		err = l.svcCtx.Store.UpdateConnection(l.ctx, c, reset)
	}
	if errors.Is(err, model.ErrConflict) {
		return nil, connectionConflict()
	}
	if err != nil {
		return nil, storeError(l.ctx, err)
	}
	l.svcCtx.Forget(c.Id)
	return &aipb.EmptyResponse{}, nil
}

func connectionConflict() error {
	return xerr.NewErrCodeMsg(409, "连接名称重复、已变更或仍有关联应用，请刷新后核对")
}
