package exportservicelogic

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
)

func validateExportProgress(total int64, rows int) error {
	if total > 10000 || rows > 10000 {
		return fmt.Errorf("导出超过 10000 行，请缩小筛选范围")
	}
	return nil
}

func exportTaskError(err error) error {
	if errors.Is(err, model.ErrDataScopeDenied) {
		return xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	if errors.Is(err, sqlx.ErrNotFound) {
		return xerr.NewErrCode(xerr.NOT_FOUND)
	}
	if strings.Contains(err.Error(), "无效") || strings.Contains(err.Error(), "必须") || strings.Contains(err.Error(), "不支持") || strings.Contains(err.Error(), "尚未") {
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, err.Error())
	}
	return xerr.NewErrCode(xerr.DB_ERROR)
}
