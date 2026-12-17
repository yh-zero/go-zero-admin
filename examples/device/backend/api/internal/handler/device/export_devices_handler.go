package device

import (
	"encoding/csv"
	"io"
	"net/http"
	"strconv"

	"go-zero-admin/application/admin/api/internal/logic/device"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/exportcsv"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func ExportDevicesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ExportDevicesReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}
		rows, err := device.NewExportDevicesLogic(r.Context(), svcCtx).ExportDevices(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=devices.csv")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if err := writeDevices(w, rows); err != nil {
			middleware.MarkAuditError(r.Context())
		}
	}
}

func writeDevices(w io.Writer, rows []*adminpb.DeviceInfo) error {
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	writer := csv.NewWriter(w)
	if err := writer.Write([]string{"资产编号", "名称", "部门ID", "归属人ID"}); err != nil {
		return err
	}
	for _, row := range rows {
		if err := writer.Write([]string{exportcsv.Safe(row.AssetCode), exportcsv.Safe(row.Name),
			strconv.FormatInt(row.DeptId, 10), strconv.FormatInt(row.OwnerId, 10)}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}
