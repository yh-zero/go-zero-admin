package aiservicelogic

import (
	"context"
	"errors"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/upstream"
	"go-zero-admin/pkg/xerr"

	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListResourcesLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewListResourcesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListResourcesLogic {
	return &ListResourcesLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ListResourcesLogic) ListResources(in *aipb.ResourcesRequest) (*aipb.ResourcesResponse, error) {
	if err := authorizeManagement(l.ctx, l.svcCtx, in.Actor, "GET", "/resources"); err != nil {
		return nil, err
	}
	_, size, err := pageBounds(in.Page, in.PageSize)
	if err != nil {
		return nil, err
	}
	conn, err := connection(l.ctx, l.svcCtx, in.ConnectionName)
	if err != nil {
		return nil, err
	}
	info, err := conn.Client.Discover(l.ctx, in.Kind, max(1, in.Page), size)
	if err != nil {
		return nil, discoveryError(err)
	}
	out := &aipb.ResourcesResponse{ConnectionId: conn.Id, ConnectionVersion: conn.Version, Protocol: info.Protocol, HasMore: info.HasMore}
	for _, r := range info.List {
		out.List = append(out.List, &aipb.Resource{Id: r.Id, Name: r.Name, Kind: r.Kind, Fields: fieldsInfo(r.Fields, nil)})
	}
	return out, nil
}

func discoveryError(err error) error {
	switch {
	case errors.Is(err, upstream.ErrConfig):
		return invalid()
	case errors.Is(err, upstream.ErrUnsupported):
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, "暂不支持该应用类型或表单参数，请核对上游应用")
	default:
		return xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "读取上游资源失败，请检查连接、权限及应用发布状态")
	}
}

func connection(ctx context.Context, s *svc.ServiceContext, name string) (svc.Connection, error) {
	if name == "" || !validText(name, 64) {
		return svc.Connection{}, invalid()
	}
	if c, ok := s.Connections[name]; ok {
		return c, nil
	}
	row, err := s.Store.Connection(ctx, name)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return svc.Connection{}, unavailable()
		}
		return svc.Connection{}, storeError(ctx, err)
	}
	c, err := s.Client(row)
	if err != nil {
		return c, unavailable()
	}
	return c, nil
}
