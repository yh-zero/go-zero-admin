package dict

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateDictLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateDictLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateDictLogic {
	return &UpdateDictLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *UpdateDictLogic) UpdateDict(req *types.UpdateDictReq) (*types.EmptyResp, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	actor := middleware.ActorFromContext(l.ctx)
	var expected *adminpb.DictExpectedValues
	if v := req.ExpectedValues; v != nil {
		expected = &adminpb.DictExpectedValues{
			Name: v.Name, Code: v.Code, Description: v.Description, Status: v.Status,
			Items: mapDictItems(v.Items), CheckItems: v.Items != nil,
		}
	}
	_, err := l.svcCtx.DictRpc.UpdateDict(l.ctx, &adminpb.UpdateDictRequest{
		ExpectedValues: expected,
		Actor:          actor, DictId: req.Id, Name: req.Name, Code: req.Code, Items: mapDictItems(req.Items), UpdateItems: req.Items != nil,
		Description: req.Description, Status: req.Status,
	})
	return &types.EmptyResp{}, err
}
