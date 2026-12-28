// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package ai

import (
	"context"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/grpc"
)

type GetThreadLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetThreadLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetThreadLogic {
	return &GetThreadLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetThreadLogic) GetThread(req *types.AiThreadReq) (resp *types.AiThreadResp, err error) {
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	if req.BeforeId != nil && req.Page > 1 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	// 每页最多 100 条，每条含 256 KiB 回答、问题与十条引用，单独放宽历史读取上限。
	out, err := l.svcCtx.AiRpc.GetThread(l.ctx, &aipb.ThreadRequest{
		Actor: actor, Id: req.Id, Page: req.Page, PageSize: req.PageSize, BeforeId: req.BeforeId,
	}, grpc.MaxCallRecvMsgSize(40<<20))
	if err != nil {
		return nil, err
	}
	return &types.AiThreadResp{Thread: mapThread(out.Thread), List: mapList(out.List, MapMessage), Total: out.Total, HasMore: out.HasMore}, nil
}
