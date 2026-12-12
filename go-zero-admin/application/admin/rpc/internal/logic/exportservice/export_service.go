package exportservicelogic

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"strings"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	errExportRows   = errors.New("导出超过 10000 行，请缩小筛选范围")
	errExportBytes  = errors.New("导出文件超过 16777215 字节，请缩小筛选范围")
	errExportParams = errors.New("导出筛选参数无效")
)

// 逐页写入，避免保留所有原始行（审计行可能包含很长的请求参数）。
func generateCSV[T any](ctx context.Context, name string, header []string, walk func(func(*T) error) error, record func(*T) []string) (string, string, int64, error) {
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	writer := csv.NewWriter(&buf)
	if err := writer.Write(header); err != nil {
		return "", "", 0, err
	}
	var count int64
	err := walk(func(row *T) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if count >= 10000 {
			return errExportRows
		}
		if err := writer.Write(record(row)); err != nil {
			return err
		}
		if buf.Len() > exportcsv.MaxTaskBytes {
			return errExportBytes
		}
		count++
		return nil
	})
	if err != nil {
		return "", "", 0, err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", "", 0, err
	}
	if buf.Len() > exportcsv.MaxTaskBytes {
		return "", "", 0, errExportBytes
	}
	return name, buf.String(), count, nil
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
