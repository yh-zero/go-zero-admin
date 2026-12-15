package exportservicelogic

import (
	"errors"
	"testing"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/exportcsv"
)

func TestValidateExportProgress(t *testing.T) {
	for _, total := range []int64{0, 10000, 10001} {
		logic := NewCreateExportTaskLogic(t.Context(), &svc.ServiceContext{SysAuditLogModel: auditPages{rows: total}})
		_, content, rows, err := logic.exportAudit(t.Context(), &model.ExportTaskRow{})
		if total <= 10000 {
			if err != nil || rows != total || content == "" {
				t.Fatalf("合法行数未正确导出: %d %v", total, err)
			}
		} else if !errors.Is(err, exportcsv.ErrTooManyRows) || content != "" || rows != 0 {
			t.Fatal("超过 10000 行必须拒绝，不能静默截断")
		}
	}
}
