package audit

import (
	"context"
	"io"
	"slices"
	"time"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type ExportAuditLogsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewExportAuditLogsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ExportAuditLogsLogic {
	return &ExportAuditLogsLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *ExportAuditLogsLogic) ExportAuditLogs(req *types.GetAuditLogListReq) ([]*adminpb.AuditLogInfo, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	// zrpc 的超时拦截器只覆盖一元调用，流从建立到收齐所有批次共用一次 RPC 预算。
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout := l.svcCtx.Config.AdminRpc.Timeout; timeout > 0 {
		ctx, cancel = context.WithTimeout(l.ctx, time.Duration(timeout)*time.Millisecond)
	} else {
		ctx, cancel = context.WithCancel(l.ctx)
	}
	defer cancel()
	stream, err := l.svcCtx.AuditRpc.ExportAuditLogs(ctx, auditLogRequest(req))
	if err != nil {
		return nil, err
	}
	// 收齐同一快照的所有批次后才允许 handler 写出 CSV，断流时仍可返回错误信封。
	var rows []*adminpb.AuditLogInfo
	var total int64
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			if int64(len(rows)) != total {
				return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
			}
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		if resp.GetPage() == nil || (len(resp.List) == 0 && resp.Page.Total != 0) {
			return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
		}
		if rows == nil {
			total = resp.Page.Total
			if total > exportcsv.MaxRows {
				return nil, xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, exportcsv.ErrTooManyRows.Error())
			}
			if total < 0 {
				return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
			}
			rows = make([]*adminpb.AuditLogInfo, 0, total)
		}
		if resp.Page.Total != total || int64(len(rows)+len(resp.List)) > total || slices.Contains(resp.List, nil) {
			return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
		}
		rows = append(rows, resp.List...)
	}
}
