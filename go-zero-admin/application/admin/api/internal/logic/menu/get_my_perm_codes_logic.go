package menu

import (
	"context"
	"go-zero-admin/pkg/xerr"
	"strings"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMyPermCodesLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetMyPermCodesLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMyPermCodesLogic {
	return &GetMyPermCodesLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *GetMyPermCodesLogic) GetMyPermCodes(req *types.GetMyPermCodesReq) (resp *types.GetMyPermCodesResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	actor := middleware.ActorFromContext(l.ctx)
	rpcResp, err := l.svcCtx.MenuRpc.GetMyPermCodes(l.ctx, &adminpb.GetMyPermCodesRequest{Actor: actor})
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(rpcResp.Codes))
	for _, code := range rpcResp.Codes {
		if unavailablePermission(l.svcCtx, code) {
			continue
		}
		codes = append(codes, code)
	}
	return &types.GetMyPermCodesResp{Codes: codes}, nil
}

func unavailablePermission(s *svc.ServiceContext, code string) bool {
	return (s.FileRpc == nil && (strings.HasPrefix(code, "sys:file:") || code == "sys:app:user:avatar")) ||
		(s.AiRpc == nil && strings.HasPrefix(code, "ai:"))
}
