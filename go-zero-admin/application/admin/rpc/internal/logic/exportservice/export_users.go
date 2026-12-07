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

type exportUserParams struct {
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	DeptId   int64  `json:"dept_id"`
	Status   int64  `json:"status"`
}

func (l *CreateExportTaskLogic) exportUsers(ctx context.Context, task *model.ExportTaskRow) (string, string, int64, error) {
	var params exportUserParams
	if task.Params != "" {
		if err := json.Unmarshal([]byte(task.Params), &params); err != nil {
			return "", "", 0, fmt.Errorf("用户导出筛选 JSON 无效")
		}
	}
	filter := model.UserListFilter{Actor: model.UserActor{UserId: task.CreatedBy, DeptId: task.DeptId}, Username: params.Username, Nickname: params.Nickname, DeptId: params.DeptId, Status: params.Status}
	rows := make([]*model.UserRow, 0)
	var total int64
	for page := int64(1); page <= 100; page++ {
		part, pageTotal, err := l.svcCtx.SysUserModel.ListUserPage(ctx, filter, page, 100)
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
	_ = writer.Write([]string{"id", "username", "dept_id", "real_name", "nickname", "phone", "email", "status", "created_at"})
	for _, row := range rows {
		_ = writer.Write([]string{
			strconv.FormatInt(row.Id, 10), exportcsv.Safe(row.Username), strconv.FormatInt(row.DeptId, 10),
			exportcsv.Safe(row.RealName), exportcsv.Safe(row.Nickname), exportcsv.Safe(row.Phone), exportcsv.Safe(row.Email),
			strconv.FormatInt(int64(row.Status), 10), time.Unix(row.CreatedAt, 0).Format(time.RFC3339),
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", "", 0, err
	}
	return fmt.Sprintf("users-export-%d.csv", task.Id), buf.String(), int64(len(rows)), nil
}
