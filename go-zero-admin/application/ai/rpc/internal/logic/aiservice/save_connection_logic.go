package aiservicelogic

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/application/ai/rpc/internal/upstream"
	"go-zero-admin/pkg/xerr"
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
	if in.Id > 0 && !in.TestOnly {
		method, path = "PUT", "/connections/:id"
	}
	if err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, method, path); err != nil {
		return nil, err
	}
	if !l.svcCtx.Editable() {
		return nil, unavailable()
	}
	c, err := l.connectionForSave(in)
	if err != nil {
		return nil, err
	}
	if in.TestOnly {
		client, err := l.svcCtx.NewConnectionClient(c, in.ApiKey)
		if err != nil {
			return nil, invalid()
		}
		if err := client.Probe(l.ctx); err != nil {
			return nil, probeError(err)
		}
		return &aipb.EmptyResponse{}, nil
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

func (l *SaveConnectionLogic) connectionForSave(in *aipb.SaveConnectionRequest) (model.AiConnection, error) {
	var c model.AiConnection
	if in.Id < 0 || in.Version < 0 || (in.Id == 0) != (in.Version == 0) || len(in.ApiKey) > 2048 || strings.IndexFunc(in.ApiKey, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return c, invalid()
	}
	if in.Id == 0 {
		// 测试必须使用空名称，即使请求交给不认识 test_only 的旧服务也无法创建连接。
		if (in.Name == "") != in.TestOnly || in.TestOnly && in.Enabled || in.ApiKey == "" {
			return c, invalid()
		}
		if strings.TrimSpace(in.Name) != in.Name || !validText(in.Name, 64) || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
			return c, invalid()
		}
		if _, ok := l.svcCtx.Connections[in.Name]; ok {
			return c, connectionConflict()
		}
		c = model.AiConnection{Name: in.Name, Platform: in.Platform, Protocol: in.Protocol, BaseUrl: strings.TrimRight(strings.TrimSpace(in.BaseUrl), "/")}
	} else {
		if in.TestOnly || in.Name != "" || in.BaseUrl != "" || in.Platform != "" {
			return c, invalid()
		}
		var err error
		c, err = l.svcCtx.Store.ConnectionById(l.ctx, in.Id)
		if err != nil {
			return c, storeError(l.ctx, err)
		}
		if c.Version != in.Version {
			return c, connectionConflict()
		}
	}
	// 连接地址失效或已从预设中移除时，仍可单独停用。
	if c.Id > 0 && !in.Enabled && in.ApiKey == "" && in.Protocol == c.Protocol {
		return c, nil
	}
	if err := l.svcCtx.ValidateBase(l.ctx, c.BaseUrl); err != nil {
		switch {
		case errors.Is(err, upstream.ErrConfig):
			return c, xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, "请填写有效的公网 HTTPS API 地址，HTTP 或非公网地址需由运维预设完整 API 前缀")
		case errors.Is(err, context.Canceled):
			return c, xerr.NewErrCode(xerr.REQUEST_CANCELED)
		case errors.Is(err, context.DeadlineExceeded):
			return c, xerr.NewErrCodeMsg(xerr.REQUEST_TIMEOUT, "解析 API 地址超时，请检查域名和服务器 DNS 配置")
		default:
			return c, xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "无法解析 API 地址，请检查域名和服务器 DNS 配置")
		}
	}
	return c, nil
}

func connectionConflict() error {
	return xerr.NewErrCodeMsg(409, "连接名称重复、已变更或仍有关联应用，请刷新后核对")
}

// 上游鉴权失败只提示核对连接，不能触发后台用户退出或回显上游响应。
func probeError(err error) error {
	switch upstream.ErrorCode(err) {
	case "auth":
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, "上游拒绝访问，请检查 API 密钥和读取权限")
	case "not_found", "schema", "protocol":
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, "上游接口不匹配，请检查平台、API 地址和协议")
	case "rate_limit":
		return xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "上游请求过于频繁，请稍后再测试")
	case "deadline":
		return xerr.NewErrCodeMsg(xerr.REQUEST_TIMEOUT, "测试连接超时，请检查 API 地址和网络")
	case "cancelled":
		return xerr.NewErrCode(xerr.REQUEST_CANCELED)
	default:
		return xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "无法连接上游，请检查 API 地址、网络和服务状态")
	}
}
