// Package exportcsv 提供统一的 CSV 输出安全处理。
package exportcsv

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const MaxRows = 10000

var (
	ErrTooManyRows  = fmt.Errorf("导出超过 %d 行，请缩小筛选范围", MaxRows)
	ErrTooManyBytes = fmt.Errorf("导出文件超过 %d 字节，请缩小筛选范围", MaxTaskBytes)
)

func IsLimitError(err error) bool {
	return errors.Is(err, ErrTooManyRows) || errors.Is(err, ErrTooManyBytes)
}

// AuditHeader 同步、异步导出共用列顺序，历史列的位置保持不变。
func AuditHeader() []string {
	return []string{"id", "user_id", "username", "module", "action", "method", "path", "result", "error_msg", "ip", "user_agent", "duration_ms", "created_at", "dept_id"}
}

func AuditDepartment(id *int64) string {
	if id == nil {
		return ""
	}
	return strconv.FormatInt(*id, 10)
}

// Safe 保留字段原文，统一处理公式前缀和前导空白。
func Safe(value string) string {
	if text := strings.TrimLeft(value, " "); text != "" && strings.ContainsRune("=+-@\t\r\n", rune(text[0])) {
		return "'" + value
	}
	return value
}
