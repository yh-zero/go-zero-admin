package securityevent

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/config"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/worker"
	"go-zero-admin/pkg/xerr"
)

const (
	Module = "security"

	ActionLoginSuccess       = "login_success"
	ActionLoginFailed        = "login_failed"
	ActionLoginLocked        = "login_locked"
	ActionAbnormalLogin      = "abnormal_login"
	ActionPasswordChanged    = "password_changed"
	ActionAdminResetPassword = "admin_reset_password"
	ActionAdminUnlock        = "admin_unlock"
	ActionAdminForceLogout   = "admin_force_logout"
	ActionDeviceRevoked      = "device_revoked"
	ActionLogoutAll          = "logout_all"
)

type Event struct {
	UserID    int64
	DeptID    *int64 // 实际操作部门，不能从被操作用户的当前主部门推断。
	Username  string
	Action    string
	Method    string
	Path      string
	IP        string
	UserAgent string
	Detail    string
	Result    int32
}

var metrics = worker.NewAuditMetrics("rpc_security")

// NewQueue 独立于普通审计，串行处理同一进程的登录，避免本次登录污染自己的历史。
func NewQueue(audit model.SysAuditLogModel, lookbackDays int) *worker.AuditQueue[model.SysAuditLog] {
	return worker.NewAuditQueue(metrics, 1, func(ctx context.Context, row model.SysAuditLog) error {
		var historyErr, alertErr error
		if row.Action == ActionLoginSuccess && lookbackDays > 0 {
			var abnormal bool
			abnormal, historyErr = abnormalLogin(ctx, audit, row, lookbackDays)
			if abnormal {
				alert := row
				alert.Action, alert.ErrorMsg = ActionAbnormalLogin, "检测到新设备和新 IP 登录"
				alertErr = insert(ctx, audit, &alert)
			}
		}
		// 查询历史或写入告警失败，仍尝试保留原始登录记录。
		return errors.Join(historyErr, alertErr, insert(ctx, audit, &row))
	})
}

func insert(ctx context.Context, audit model.SysAuditLogModel, row *model.SysAuditLog) error {
	write, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return audit.InsertEvent(write, row, row.CreatedAt.Unix())
}

func abnormalLogin(ctx context.Context, audit model.SysAuditLogModel, row model.SysAuditLog, days int) (bool, error) {
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	device := jwtx.DeviceName(row.UserAgent)
	var seen, known bool
	err := audit.WalkLoginHistory(lookup, model.AuditLogListFilter{
		Module: Module, Action: ActionLoginSuccess, UserId: row.UserId.Int64,
		StartTime: row.CreatedAt.Add(-time.Duration(days) * 24 * time.Hour).Unix(), EndTime: row.CreatedAt.Unix(),
	}, func(ip, userAgent string) bool {
		seen = true
		known = ip == row.Ip || jwtx.DeviceName(userAgent) == device
		return !known
	})
	// 查询中途失败或超时，不能把未检查的历史当成从未使用过。
	return err == nil && seen && !known, err
}

// Submit 只保留安全字段的值，不持有请求、操作者指针或会话信息。
func Submit(queue *worker.AuditQueue[model.SysAuditLog], event Event) bool {
	if queue == nil || event.UserID < 0 || (event.Result != 1 && event.Result != 2) || event.Action == "" {
		return false
	}
	var dept sql.NullInt64
	if event.DeptID != nil {
		dept = sql.NullInt64{Int64: *event.DeptID, Valid: true}
	}
	return queue.Submit(model.SysAuditLog{
		CreatedAt: time.Now(),
		UserId:    sql.NullInt64{Int64: event.UserID, Valid: event.UserID > 0},
		DeptId:    dept,
		Username:  safeText(event.Username, 64),
		Module:    Module,
		Action:    safeText(event.Action, 32),
		Method:    safeText(event.Method, 8),
		Path:      safeText(event.Path, 255),
		Result:    int64(event.Result),
		ErrorMsg:  safeText(event.Detail, 512),
		Ip:        safeText(event.IP, 64),
		UserAgent: safeText(event.UserAgent, 512),
	})
}

func List(ctx context.Context, auditModel model.SysAuditLogModel, userID int64, action string, page, pageSize int64) (*adminpb.ListSecurityEventsResponse, error) {
	if auditModel == nil || userID <= 0 || page < 0 || pageSize < 0 || pageSize > 100 || len(action) > 64 || !validActionFilter(action) {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	filter := model.AuditLogListFilter{Module: Module, UserId: userID, Action: action}
	rows, total, err := auditModel.ListAuditLogPage(ctx, filter, page, pageSize)
	if err != nil {
		return nil, xerr.NewDBError(err)
	}
	_, abnormal, err := auditModel.ListAuditLogPage(ctx, model.AuditLogListFilter{
		Module: Module, UserId: userID, Action: ActionAbnormalLogin, StartTime: time.Now().Add(-config.AbnormalLoginSummaryDays * 24 * time.Hour).Unix(),
	}, 1, 1)
	if err != nil {
		return nil, xerr.NewDBError(err)
	}
	list := make([]*adminpb.SecurityEventInfo, 0, len(rows))
	for _, row := range rows {
		list = append(list, &adminpb.SecurityEventInfo{
			Id: row.Id, Action: row.Action, Result: row.Result, Ip: row.IP,
			UserAgent: row.UserAgent, Detail: row.ErrorMsg, CreatedAt: row.CreatedAt,
		})
	}
	return &adminpb.ListSecurityEventsResponse{List: list, Page: &adminpb.PageResponse{Total: total}, AbnormalCount: abnormal}, nil
}

func validActionFilter(action string) bool {
	for _, r := range action {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func safeText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) {
		return ""
	}
	for i := range value {
		if limit == 0 {
			return strings.Clone(value[:i])
		}
		limit--
	}
	return strings.Clone(value)
}
