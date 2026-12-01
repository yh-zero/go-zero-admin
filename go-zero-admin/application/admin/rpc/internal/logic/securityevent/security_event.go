package securityevent

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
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

var ErrInvalidFilter = errors.New("invalid security event filter")

type Event struct {
	UserID    int64
	Username  string
	Action    string
	Method    string
	Path      string
	IP        string
	UserAgent string
	Detail    string
	Result    int32
}

// Record 只写安全字段；调用方负责决定是否影响主流程。
func Record(ctx context.Context, auditModel model.SysAuditLogModel, event Event) error {
	if auditModel == nil || event.UserID < 0 || (event.Result != 1 && event.Result != 2) || event.Action == "" {
		return ErrInvalidFilter
	}
	_, err := auditModel.Insert(ctx, &model.SysAuditLog{
		UserId:    sql.NullInt64{Int64: event.UserID, Valid: event.UserID > 0},
		Username:  safeText(event.Username, 64),
		Module:    Module,
		Action:    safeText(event.Action, 64),
		Method:    safeText(event.Method, 8),
		Path:      safeText(event.Path, 255),
		Result:    int64(event.Result),
		ErrorMsg:  safeText(event.Detail, 512),
		Ip:        safeText(event.IP, 64),
		UserAgent: safeText(event.UserAgent, 512),
	})
	return err
}

func List(ctx context.Context, auditModel model.SysAuditLogModel, userID int64, action string, page, pageSize int64) (*adminpb.ListSecurityEventsResponse, error) {
	if auditModel == nil || userID <= 0 || page < 0 || pageSize < 0 || pageSize > 100 || len(action) > 64 || !validActionFilter(action) {
		return nil, ErrInvalidFilter
	}
	filter := model.AuditLogListFilter{Module: Module, UserId: userID, Action: action}
	rows, total, err := auditModel.ListAuditLogPage(ctx, filter, page, pageSize)
	if err != nil {
		return nil, err
	}
	_, abnormal, err := auditModel.ListAuditLogPage(ctx, model.AuditLogListFilter{
		Module: Module, UserId: userID, Action: ActionAbnormalLogin, StartTime: time.Now().Add(-7 * 24 * time.Hour).Unix(),
	}, 1, 1)
	if err != nil {
		return nil, err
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
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
