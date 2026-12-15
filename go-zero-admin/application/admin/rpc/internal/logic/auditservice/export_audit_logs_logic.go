package auditservicelogic

import (
	"context"
	"errors"
	"slices"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type ExportAuditLogsLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewExportAuditLogsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ExportAuditLogsLogic {
	return &ExportAuditLogsLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *ExportAuditLogsLogic) ExportAuditLogs(in *adminpb.GetAuditLogListRequest, stream adminpb.AuditService_ExportAuditLogsServer) error {
	// 完成快照读取和行数检查后再发送，避免慢连接占用事务。
	var rows []*model.AuditLogRow
	err := l.svcCtx.SysAuditLogModel.WalkExportAudit(l.ctx, auditLogFilter(in), func(row *model.AuditLogRow) error {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		if len(rows) >= exportcsv.MaxRows {
			return exportcsv.ErrTooManyRows
		}
		rows = append(rows, row)
		return nil
	})
	if ctxErr := l.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, exportcsv.ErrTooManyRows) {
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, exportcsv.ErrTooManyRows.Error())
	}
	if err != nil {
		return auditQueryError(l.Logger, err)
	}

	// 游标不读取 params，其余字段按 utf8mb4 最大列宽计算，每 256 行不足 2 MiB。
	for batch := range slices.Chunk(rows, 256) {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		if err := stream.Send(auditLogResponse(batch, int64(len(rows)))); err != nil {
			return err
		}
	}
	return nil
}
