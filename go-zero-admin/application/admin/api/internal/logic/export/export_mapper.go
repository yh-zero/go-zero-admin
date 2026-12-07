package export

import (
	"go-zero-admin/application/admin/api/internal/types"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
)

func mapExportTask(row *adminpb.ExportTaskInfo) *types.ExportTaskInfo {
	return &types.ExportTaskInfo{Id: row.Id, Type: row.Type, Status: row.Status, Params: row.Params, ResultName: row.ResultName, TotalRows: row.TotalRows, Error: row.Error, CreatedAt: row.CreatedAt, StartedAt: row.StartedAt, CompletedAt: row.CompletedAt}
}
