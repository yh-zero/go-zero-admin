package profileservicelogic

import (
	"context"
	"errors"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetAccessContextLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetAccessContextLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetAccessContextLogic {
	return &GetAccessContextLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetAccessContextLogic) GetAccessContext(in *adminpb.GetAccessContextRequest) (*adminpb.GetAccessContextResponse, error) {
	if in.GetUserId() <= 0 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	row, err := l.svcCtx.SysUserModel.ReadAccessContext(l.ctx, in.UserId)
	if errors.Is(err, model.ErrNotFound) {
		return nil, xerr.NewErrCode(xerr.USER_NOT_FOUND)
	}
	if err != nil || row.Revision <= 0 {
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	return &adminpb.GetAccessContextResponse{UserId: in.UserId, Username: row.Username, Status: row.Status, DeptId: row.DeptID, DepartmentIds: row.Allowed, PolicyRevision: row.Revision}, nil
}
