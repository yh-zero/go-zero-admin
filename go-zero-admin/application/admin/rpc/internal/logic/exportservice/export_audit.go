package exportservicelogic

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/exportcsv"
)

type exportAuditParams struct {
	Module        string `json:"module"`
	Action        string `json:"action"`
	UserId        int64  `json:"user_id"`
	Username      string `json:"username"`
	Method        string `json:"method"`
	Path          string `json:"path"`
	IP            string `json:"ip"`
	Result        int64  `json:"result"`
	StartTime     int64  `json:"start_time"`
	EndTime       int64  `json:"end_time"`
	MinDurationMs int64  `json:"min_duration_ms"`
	MaxDurationMs int64  `json:"max_duration_ms"`
}

func (l *CreateExportTaskLogic) exportAudit(ctx context.Context, task *model.ExportTaskRow) (string, string, int64, error) {
	var params exportAuditParams
	if task.Params != "" {
		if err := json.Unmarshal([]byte(task.Params), &params); err != nil {
			return "", "", 0, fmt.Errorf("审计导出筛选 JSON 无效")
		}
	}
	filter := model.AuditLogListFilter{
		Module: params.Module, Action: params.Action, UserId: params.UserId, Username: params.Username,
		Method: params.Method, Path: params.Path, IP: params.IP, Result: params.Result,
		StartTime: params.StartTime, EndTime: params.EndTime, MinDurationMs: params.MinDurationMs, MaxDurationMs: params.MaxDurationMs,
	}
	rows := make([]*model.AuditLogRow, 0)
	var total int64
	for page := int64(1); page <= 100; page++ {
		part, pageTotal, err := l.svcCtx.SysAuditLogModel.ListAuditLogPage(ctx, filter, page, 100)
		total = pageTotal
		if err != nil {
			return "", "", 0, err
		}
		if err := validateExportProgress(total, len(rows)); err != nil {
			return "", "", 0, err
		}
		rows = append(rows, part...)
		if len(rows) >= int(total) || len(part) == 0 {
			break
		}
	}
	if len(rows) < int(total) {
		return "", "", 0, fmt.Errorf("导出超过 10000 行，请缩小筛选范围")
	}
	if err := validateExportProgress(total, len(rows)); err != nil {
		return "", "", 0, fmt.Errorf("导出超过 10000 行，请缩小筛选范围")
	}
	buf := new(bytes.Buffer)
	buf.Write([]byte{0xef, 0xbb, 0xbf})
	writer := csv.NewWriter(buf)
	_ = writer.Write([]string{"id", "user_id", "username", "module", "action", "method", "path", "result", "error_msg", "ip", "user_agent", "duration_ms", "created_at"})
	for _, row := range rows {
		_ = writer.Write([]string{
			strconv.FormatInt(row.Id, 10), strconv.FormatInt(row.UserId, 10), exportcsv.Safe(row.Username),
			exportcsv.Safe(row.Module), exportcsv.Safe(row.Action), exportcsv.Safe(row.Method), exportcsv.Safe(row.Path),
			strconv.FormatInt(int64(row.Result), 10), exportcsv.Safe(row.ErrorMsg), exportcsv.Safe(row.IP), exportcsv.Safe(row.UserAgent),
			strconv.FormatInt(int64(row.DurationMs), 10), time.Unix(row.CreatedAt, 0).Format(time.RFC3339),
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", "", 0, err
	}
	return fmt.Sprintf("audit-export-%d.csv", task.Id), buf.String(), int64(len(rows)), nil
}
