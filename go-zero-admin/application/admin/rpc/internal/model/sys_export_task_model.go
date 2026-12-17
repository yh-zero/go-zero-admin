package model

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/exportcsv"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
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
	Next(context.Context) (*ExportTaskRow, error)
	Claim(context.Context, int64, string) (bool, error)
	Release(context.Context, int64, string) error
	Complete(context.Context, int64, string, string, string, int64) error
	Fail(context.Context, int64, string, string) error
	PurgeExpired(ctx context.Context, batch int) (int64, error)
}

type exportTaskModel struct {
	conn          sqlx.SqlConn
	retentionDays int
}

func NewExportTaskModel(conn sqlx.SqlConn, retentionDays int) ExportTaskModel {
	return &exportTaskModel{conn: conn, retentionDays: retentionDays}
}

const exportTaskFields = "SELECT id,type,status,COALESCE(params,'') AS params,result_name,total_rows,error,created_by,dept_id,UNIX_TIMESTAMP(created_at) AS created_at,COALESCE(UNIX_TIMESTAMP(started_at),0) AS started_at,COALESCE(UNIX_TIMESTAMP(completed_at),0) AS completed_at"
const exportTaskSelect = exportTaskFields + ",'' AS result_content FROM sys_export_task"
const exportTaskOwner = "created_by=? AND dept_id=?"
const expiredExport = "status IN ('succeeded','failed') AND completed_at IS NOT NULL AND completed_at < NOW() - INTERVAL ? DAY"
const MaxExportCleanupBatch = 100

// 读路径与清理共用过期条件，积压期间也不能下载过期正文。
func (m *exportTaskModel) visibleTasks(actor *adminpb.Actor) (string, []any) {
	args := []any{actor.UserId, actor.DeptId}
	if m.retentionDays > 0 {
		return exportTaskOwner + " AND NOT (" + expiredExport + ")", append(args, m.retentionDays)
	}
	return exportTaskOwner, args
}

// 按完成时间索引从最旧的终态任务开始，完成顺序不同于任务的创建顺序。
func (m *exportTaskModel) PurgeExpired(ctx context.Context, batch int) (int64, error) {
	if m.retentionDays <= 0 || batch < 1 || batch > MaxExportCleanupBatch {
		return 0, errors.New("导出清理参数无效")
	}
	result, err := m.conn.ExecCtx(ctx, "DELETE FROM sys_export_task WHERE "+expiredExport+schemaGuard+" ORDER BY completed_at,id LIMIT ?", m.retentionDays, batch)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (m *exportTaskModel) Create(ctx context.Context, actor *adminpb.Actor, taskType, params string) (int64, error) {
	if actor.GetUserId() <= 0 || actor.GetDeptId() < 0 {
		return 0, ErrDataScopeDenied
	}
	if (taskType != "users" && taskType != "audit") || !exportcsv.ValidTaskParams(params) {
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
	where, args := m.visibleTasks(actor)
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
	where, args := m.visibleTasks(actor)
	err := m.conn.QueryRowCtx(ctx, row, query+" WHERE "+where+" AND id=?", append(args, id)...)
	return row, err
}

const staleExport = "status='running' AND (started_at IS NULL OR started_at < NOW() - INTERVAL 10 MINUTE)"

// Next 先找失去执行者的任务。两个子查询各取一行，领取竞争由 Claim 裁决。
func (m *exportTaskModel) Next(ctx context.Context) (*ExportTaskRow, error) {
	row := new(ExportTaskRow)
	err := m.conn.QueryRowCtx(ctx, row, exportTaskSelect+" WHERE id=COALESCE("+
		"(SELECT id FROM sys_export_task WHERE "+staleExport+" ORDER BY started_at,id LIMIT 1),"+
		"(SELECT id FROM sys_export_task WHERE status='pending' ORDER BY id LIMIT 1))"+schemaGuard)
	if errors.Is(err, sqlx.ErrNotFound) {
		return nil, nil
	}
	return row, err
}

func (m *exportTaskModel) Claim(ctx context.Context, id int64, token string) (bool, error) {
	if token == "" {
		return false, ErrExportClaimLost
	}
	result, err := m.conn.ExecCtx(ctx, "UPDATE sys_export_task SET status='running',claim_token=?,started_at=NOW(),error='' WHERE id=? AND (status='pending' OR ("+staleExport+"))"+schemaGuard, token, id)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

var ErrExportClaimLost = errors.New("导出任务已由其他执行者接管或结束")

func (m *exportTaskModel) Release(ctx context.Context, id int64, token string) error {
	return m.updateClaim(ctx, "status='pending',started_at=NULL,completed_at=NULL", id, token)
}

func (m *exportTaskModel) Complete(ctx context.Context, id int64, token, name, content string, total int64) error {
	return m.updateClaim(ctx, "status='succeeded',result_name=?,result_content=?,total_rows=?,completed_at=NOW()", name, content, total, id, token)
}

func (m *exportTaskModel) Fail(ctx context.Context, id int64, token, message string) error {
	if len(message) > 512 {
		message = message[:512]
		for len(message) > 0 && !utf8.ValidString(message) {
			message = message[:len(message)-1]
		}
	}
	return m.updateClaim(ctx, "status='failed',error=?,completed_at=NOW()", message, id, token)
}

func (m *exportTaskModel) updateClaim(ctx context.Context, fields string, args ...any) error {
	result, err := m.conn.ExecCtx(ctx, "UPDATE sys_export_task SET "+fields+",claim_token='' WHERE id=? AND status='running' AND claim_token=? AND claim_token<>''", args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrExportClaimLost
	}
	return nil
}
