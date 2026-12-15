package exportservicelogic

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/exportcsv"
)

type exportUserParams struct {
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	DeptId   int64  `json:"dept_id"`
	Status   int64  `json:"status"`
}

var userExportHeader = []string{"id", "username", "dept_id", "real_name", "nickname", "phone", "email", "status", "created_at"}

// 历史任务没有独立的成员快照，按 CSV 记录读取，带引号的换行也属于同一行用户。
func exportedUserRows(task *model.ExportTaskRow) ([]model.ExportedUser, error) {
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(task.ResultContent, "\uFEFF")))
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, userExportHeader) || task.TotalRows < 0 || task.TotalRows > exportcsv.MaxRows {
		return nil, model.ErrDataScopeDenied
	}
	rows := make([]model.ExportedUser, 0, task.TotalRows)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || int64(len(rows)) >= task.TotalRows {
			return nil, model.ErrDataScopeDenied
		}
		id, idErr := strconv.ParseInt(record[0], 10, 64)
		dept, deptErr := strconv.ParseInt(record[2], 10, 64)
		if idErr != nil || id <= 0 || deptErr != nil || dept < 0 {
			return nil, model.ErrDataScopeDenied
		}
		rows = append(rows, model.ExportedUser{Id: id, DeptId: dept})
	}
	if int64(len(rows)) != task.TotalRows {
		return nil, model.ErrDataScopeDenied
	}
	return rows, nil
}

func (l *CreateExportTaskLogic) exportUsers(ctx context.Context, task *model.ExportTaskRow) (string, string, int64, error) {
	var params exportUserParams
	if task.Params != "" {
		if err := json.Unmarshal([]byte(task.Params), &params); err != nil {
			return "", "", 0, errExportParams
		}
	}
	actor := model.UserActor{UserId: task.CreatedBy, DeptId: task.DeptId}
	filter := model.UserListFilter{Actor: actor.WithAction("export", "POST", "/v1/sys/export/tasks"), Username: params.Username, Nickname: params.Nickname, DeptId: params.DeptId, Status: params.Status}
	return generateCSV(ctx, fmt.Sprintf("users-export-%d.csv", task.Id), userExportHeader,
		func(visit func(*model.UserRow) error) error {
			return l.svcCtx.SysUserModel.WalkExportUsers(ctx, filter, visit)
		},
		func(row *model.UserRow) []string {
			return []string{
				strconv.FormatInt(row.Id, 10), exportcsv.Safe(row.Username), strconv.FormatInt(row.DeptId, 10),
				exportcsv.Safe(row.RealName), exportcsv.Safe(row.Nickname), exportcsv.Safe(row.Phone), exportcsv.Safe(row.Email),
				strconv.FormatInt(int64(row.Status), 10), time.Unix(row.CreatedAt, 0).Format(time.RFC3339),
			}
		})
}
