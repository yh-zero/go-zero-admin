// Package exportcsv 提供统一的 CSV 输出安全处理。
package exportcsv

import (
	"strconv"
	"strings"
)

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

func Safe(value string) string {
	if strings.HasPrefix(value, "=") || strings.HasPrefix(value, "+") || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "@") || strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") {
		return "'" + value
	}
	return value
}
