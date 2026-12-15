package menu

import (
	"context"
	"strings"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMyMenusLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetMyMenusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMyMenusLogic {
	return &GetMyMenusLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *GetMyMenusLogic) GetMyMenus(req *types.GetMyMenusReq) (resp *types.GetMyMenusResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	actor := middleware.ActorFromContext(l.ctx)
	rpcResp, err := l.svcCtx.MenuRpc.GetMyMenus(l.ctx, &adminpb.GetMyMenusRequest{Actor: actor})
	if err != nil {
		return nil, err
	}
	list := make([]*types.MenuInfo, 0, len(rpcResp.List))
	codes := make([]string, 0)
	seen := make(map[string]bool)
	for _, m := range rpcResp.List {
		// 与独立权限码接口一致，按钮权限按权限码过滤，菜单展示另按路径与组件过滤。
		if m.Type == 3 && m.PermCode != "" && !seen[m.PermCode] && (l.svcCtx.FileRpc != nil || !filePermission(m.PermCode)) {
			seen[m.PermCode] = true
			codes = append(codes, m.PermCode)
		}
		if l.svcCtx.FileRpc == nil && (strings.TrimRight(m.Path, "/") == "/sys/file" || m.Component == "file" || filePermission(m.PermCode)) {
			continue
		}
		list = append(list, mapMenuInfo(m))
	}
	return &types.GetMyMenusResp{List: list, PermCodes: codes}, nil
}
