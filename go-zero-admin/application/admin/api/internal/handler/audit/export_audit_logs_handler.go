package audit

import (
	"encoding/csv"
	"io"
	"net/http"
	"strconv"
	"time"

	"go-zero-admin/application/admin/api/internal/logic/audit"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/exportcsv"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func ExportAuditLogsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.GetAuditLogListReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}
		rows, err := audit.NewExportAuditLogsLogic(r.Context(), svcCtx).ExportAuditLogs(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="audit-logs.csv"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if err := writeAuditCSV(w, rows); err != nil {
			middleware.MarkAuditError(r.Context())
		}
	}
}

func writeAuditCSV(w io.Writer, rows []*adminpb.AuditLogInfo) error {
	if _, err := w.Write([]byte{0xef, 0xbb, 0xbf}); err != nil {
		return err
	}
	writer := csv.NewWriter(w)
	if err := writer.Write(exportcsv.AuditHeader()); err != nil {
		return err
	}
	zone := time.FixedZone("Asia/Shanghai", 8*3600)
	for _, row := range rows {
		if err := writer.Write([]string{
			strconv.FormatInt(row.Id, 10), strconv.FormatInt(row.UserId, 10),
			exportcsv.Safe(row.Username), exportcsv.Safe(row.Module), exportcsv.Safe(row.Action), exportcsv.Safe(row.Method), exportcsv.Safe(row.Path),
			strconv.FormatInt(int64(row.Result), 10), exportcsv.Safe(row.ErrorMsg), exportcsv.Safe(row.Ip), exportcsv.Safe(row.UserAgent),
			strconv.FormatInt(int64(row.DurationMs), 10), time.Unix(row.CreatedAt, 0).In(zone).Format(time.DateTime),
			exportcsv.AuditDepartment(row.DeptId),
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}
