package model

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
)

type ExportTaskRow struct {
	Id            int64  `db:"id"`
	Type          string `db:"type"`
	Status        string `db:"status"`
	Params        string `db:"params"`
	ResultName    string `db:"result_name"`
	ResultContent string `db:"result_content"`
	TotalRows     int64  `db:"total_rows"`
	Error         string `db:"error"`
	CreatedBy     int64  `db:"created_by"`
	DeptId        int64  `db:"dept_id"`
	CreatedAt     int64  `db:"created_at"`
	StartedAt     int64  `db:"started_at"`
	CompletedAt   int64  `db:"completed_at"`
}

type ExportTaskModel interface {
	Create(context.Context, *adminpb.Actor, string, string) (int64, error)
	ListOwned(context.Context, *adminpb.Actor, string, int64, int64) ([]*ExportTaskRow, int64, error)
	FindOwned(context.Context, *adminpb.Actor, int64, bool) (*ExportTaskRow, error)
	FindForWorker(context.Context, int64) (*ExportTaskRow, error)
	Claim(context.Context, int64) (bool, error)
	Complete(context.Context, int64, string, string, int64) error
	Fail(context.Context, int64, string) error
	ListPendingIDs(context.Context) ([]int64, error)
	RequeueStale(context.Context) error
}

type exportTaskModel struct{ conn sqlx.SqlConn }

func NewExportTaskModel(conn sqlx.SqlConn) ExportTaskModel { return &exportTaskModel{conn: conn} }

const exportTaskFields = "SELECT id,type,status,COALESCE(params,'') AS params,result_name,total_rows,error,created_by,dept_id,UNIX_TIMESTAMP(created_at) AS created_at,COALESCE(UNIX_TIMESTAMP(started_at),0) AS started_at,COALESCE(UNIX_TIMESTAMP(completed_at),0) AS completed_at"
const exportTaskSelect = exportTaskFields + ",'' AS result_content FROM sys_export_task"
const exportTaskOwner = "created_by=? AND dept_id=?"

func (m *exportTaskModel) Create(ctx context.Context, actor *adminpb.Actor, taskType, params string) (int64, error) {
	if actor.GetUserId() <= 0 || actor.GetDeptId() < 0 {
		return 0, ErrDataScopeDenied
	}
	if (taskType != "users" && taskType != "audit") || len(params) > 4096 {
		return 0, fmt.Errorf("导出任务参数无效")
	}
	result, err := m.conn.ExecCtx(ctx, "INSERT INTO sys_export_task (type,params,created_by,dept_id) VALUES (?,?,?,?)", taskType, params, actor.UserId, actor.DeptId)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (m *exportTaskModel) ListOwned(ctx context.Context, actor *adminpb.Actor, status string, page, pageSize int64) ([]*ExportTaskRow, int64, error) {
	if actor.GetUserId() <= 0 || actor.GetDeptId() < 0 {
		return nil, 0, ErrDataScopeDenied
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	where := exportTaskOwner
	args := []any{actor.UserId, actor.DeptId}
	if status != "" {
		where += " AND status=?"
		args = append(args, status)
	}
	var total int64
	if err := m.conn.QueryRowCtx(ctx, &total, "SELECT COUNT(*) FROM sys_export_task WHERE "+where, args...); err != nil {
		return nil, 0, err
	}
	rows := make([]*ExportTaskRow, 0)
	args = append(args, pageSize, (page-1)*pageSize)
	err := m.conn.QueryRowsCtx(ctx, &rows, exportTaskSelect+" WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?", args...)
	return rows, total, err
}

func (m *exportTaskModel) FindOwned(ctx context.Context, actor *adminpb.Actor, id int64, withContent bool) (*ExportTaskRow, error) {
	if actor.GetUserId() <= 0 || actor.GetDeptId() < 0 {
		return nil, ErrDataScopeDenied
	}
	query := exportTaskSelect
	if withContent {
		query = exportTaskFields + ",COALESCE(result_content,'') AS result_content FROM sys_export_task"
	}
	row := new(ExportTaskRow)
	err := m.conn.QueryRowCtx(ctx, row, query+" WHERE "+exportTaskOwner+" AND id=?", actor.UserId, actor.DeptId, id)
	return row, err
}

func (m *exportTaskModel) FindForWorker(ctx context.Context, id int64) (*ExportTaskRow, error) {
	row := new(ExportTaskRow)
	err := m.conn.QueryRowCtx(ctx, row, exportTaskSelect+" WHERE id=?", id)
	return row, err
}

func (m *exportTaskModel) Claim(ctx context.Context, id int64) (bool, error) {
	result, err := m.conn.ExecCtx(ctx, "UPDATE sys_export_task SET status='running',started_at=NOW(),error='' WHERE id=? AND status='pending'", id)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (m *exportTaskModel) Complete(ctx context.Context, id int64, name, content string, total int64) error {
	result, err := m.conn.ExecCtx(ctx, "UPDATE sys_export_task SET status='succeeded',result_name=?,result_content=?,total_rows=?,completed_at=NOW() WHERE id=? AND status='running'", name, content, total, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("导出任务状态已变化，不能标记完成")
	}
	return nil
}

func (m *exportTaskModel) Fail(ctx context.Context, id int64, message string) error {
	if len(message) > 512 {
		for len(message) > 512 {
			_, size := utf8.DecodeLastRuneInString(message)
			message = message[:len(message)-size]
		}
	}
	result, err := m.conn.ExecCtx(ctx, "UPDATE sys_export_task SET status='failed',error=?,completed_at=NOW() WHERE id=? AND status='running'", message, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("导出任务状态已变化，不能标记失败")
	}
	return nil
}

func (m *exportTaskModel) ListPendingIDs(ctx context.Context) ([]int64, error) {
	ids := make([]int64, 0)
	err := m.conn.QueryRowsCtx(ctx, &ids, "SELECT id FROM sys_export_task WHERE status='pending' ORDER BY id LIMIT 100")
	return ids, err
}

func (m *exportTaskModel) RequeueStale(ctx context.Context) error {
	_, err := m.conn.ExecCtx(ctx, "UPDATE sys_export_task SET status='pending',error='服务重启后重新排队' WHERE status='running' AND started_at < DATE_SUB(NOW(), INTERVAL 10 MINUTE)")
	return err
}
