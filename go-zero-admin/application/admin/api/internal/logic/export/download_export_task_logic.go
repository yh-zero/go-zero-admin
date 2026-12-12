// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package export

import (
	"context"
	"time"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

type DownloadExportTaskLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewDownloadExportTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *DownloadExportTaskLogic {
	return &DownloadExportTaskLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *DownloadExportTaskLogic) DownloadExportTask(req *types.DownloadExportTaskReq) (*adminpb.DownloadExportTaskResponse, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	return l.svcCtx.ExportRpc.DownloadExportTask(l.ctx, &adminpb.DownloadExportTaskRequest{Actor: middleware.ActorFromContext(l.ctx), Id: req.Id},
		// 为文件名（最多 255 个 utf8mb4 字符）和 protobuf 编码预留空间。
		grpc.MaxCallRecvMsgSize(exportcsv.MaxTaskBytes+2048), zrpc.WithCallTimeout(25*time.Second))
}
