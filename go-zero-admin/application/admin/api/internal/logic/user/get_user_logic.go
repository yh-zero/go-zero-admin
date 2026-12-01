package user

import (
	"context"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/pkg/xerr"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetUserLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetUserLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetUserLogic {
	return &GetUserLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *GetUserLogic) GetUser(req *types.GetUserReq) (resp *types.GetUserResp, err error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	rpcResp, err := l.svcCtx.UserRpc.GetUser(l.ctx, &adminpb.GetUserRequest{Actor: middleware.ActorFromContext(l.ctx), UserId: req.Id})
	if err != nil {
		return nil, err
	}
	u := rpcResp.User
	return &types.GetUserResp{User: &types.UserInfo{
		Id: u.Id, Username: u.Username, Nickname: u.Nickname,
		RealName: u.RealName, Email: u.Email, Phone: u.Phone,
		DeptId: u.DeptId, DeptName: u.DeptName,
		AvatarFileId: u.AvatarFileId, AvatarUrl: u.AvatarUrl, Gender: u.Gender, Status: u.Status,
		Remark: u.Remark, LastLoginAt: u.LastLoginAt, LastLoginIp: u.LastLoginIP,
		FailedLoginCount: u.FailedLoginCount, LockedUntil: u.LockedUntil,
		CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt, RoleIds: append([]int64{}, u.RoleIds...),
	}}, nil
}
