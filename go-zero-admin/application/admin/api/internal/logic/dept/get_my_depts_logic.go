// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package dept

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetMyDeptsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetMyDeptsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetMyDeptsLogic {
	return &GetMyDeptsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetMyDeptsLogic) GetMyDepts(req *types.GetMyDeptsReq) (resp *types.GetMyDeptsResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	result, err := l.svcCtx.DeptRpc.GetMyDepts(l.ctx, &adminpb.GetMyDeptsRequest{Actor: middleware.ActorFromContext(l.ctx), Compact: req.Compact})
	if err != nil {
		return nil, err
	}
	list := make([]*types.MyDeptInfo, 0, len(result.List))
	for _, d := range result.List {
		// 旧 RPC 可能返回完整信息，API 始终按请求裁剪。
		item := &types.MyDeptInfo{Id: d.Id, Name: d.Name}
		if !req.Compact {
			item.ParentId, item.Leader, item.LeaderUserId = &d.ParentId, &d.Leader, &d.LeaderUserId
			item.Phone, item.Email, item.Sort, item.Status = &d.Phone, &d.Email, &d.Sort, &d.Status
			item.Path, item.CreatedAt = &d.Path, &d.CreatedAt
			item.MemberCount, item.MembersVisible = &d.MemberCount, &d.MembersVisible
		}
		list = append(list, item)
	}
	return &types.GetMyDeptsResp{List: list}, nil
}
