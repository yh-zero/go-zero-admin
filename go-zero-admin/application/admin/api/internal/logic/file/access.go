package file

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/pkg/xerr"
)

func fileUserID(ctx context.Context, s *svc.ServiceContext) (int64, error) {
	id, _ := ctx.Value(middleware.CtxKeyUserID).(int64)
	if id <= 0 {
		return 0, xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	if s.FileRpc == nil {
		return 0, xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "文件服务未启用")
	}
	return id, nil
}
