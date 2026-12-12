package exportservicelogic

import (
	"context"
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
			return "", "", 0, errExportParams
		}
	}
	filter := model.AuditLogListFilter{
		Module: params.Module, Action: params.Action, UserId: params.UserId, Username: params.Username,
		Method: params.Method, Path: params.Path, IP: params.IP, Result: params.Result,
		StartTime: params.StartTime, EndTime: params.EndTime, MinDurationMs: params.MinDurationMs, MaxDurationMs: params.MaxDurationMs,
	}
	return generateCSV(ctx, fmt.Sprintf("audit-export-%d.csv", task.Id), exportcsv.AuditHeader(),
		func(visit func(*model.AuditLogRow) error) error {
			return l.svcCtx.SysAuditLogModel.WalkExportAudit(ctx, filter, visit)
		},
		func(row *model.AuditLogRow) []string {
			return []string{
				strconv.FormatInt(row.Id, 10), strconv.FormatInt(row.UserId, 10), exportcsv.Safe(row.Username),
				exportcsv.Safe(row.Module), exportcsv.Safe(row.Action), exportcsv.Safe(row.Method), exportcsv.Safe(row.Path),
				strconv.FormatInt(int64(row.Result), 10), exportcsv.Safe(row.ErrorMsg), exportcsv.Safe(row.IP), exportcsv.Safe(row.UserAgent),
				strconv.FormatInt(int64(row.DurationMs), 10), time.Unix(row.CreatedAt, 0).Format(time.RFC3339),
				exportcsv.AuditDepartment(row.DepartmentID()),
			}
		})
}
