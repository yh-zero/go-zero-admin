package securityevent

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"go-zero-admin/application/admin/rpc/internal/model"
)

type fakeAuditModel struct {
	model.SysAuditLogModel
	inserted []model.SysAuditLog
	rows     []model.AuditLogRow
}

func (f *fakeAuditModel) Insert(_ context.Context, data *model.SysAuditLog) (sql.Result, error) {
	f.inserted = append(f.inserted, *data)
	return nil, nil
}

func (f *fakeAuditModel) ListAuditLogPage(_ context.Context, filter model.AuditLogListFilter, _, _ int64) ([]*model.AuditLogRow, int64, error) {
	if filter.Action == ActionAbnormalLogin {
		return nil, 2, nil
	}
	rows := make([]*model.AuditLogRow, 0, len(f.rows))
	for i := range f.rows {
		rows = append(rows, &f.rows[i])
	}
	return rows, int64(len(rows)), nil
}

func TestRecordSecurityEventOmitsUnexpectedSensitiveFields(t *testing.T) {
	model := &fakeAuditModel{}
	err := Record(context.Background(), model, Event{
		UserID: 1, Username: strings.Repeat("a", 100), Action: ActionLoginSuccess, Method: "POST",
		Path: "/v1/sys/auth/login", IP: "127.0.0.1", UserAgent: "test", Detail: "登录成功", Result: 1,
	})
	if err != nil || len(model.inserted) != 1 {
		t.Fatalf("record failed: %v", err)
	}
	event := model.inserted[0]
	if event.Module != Module || event.Action != ActionLoginSuccess || event.Params.Valid || event.UserId.Int64 != 1 {
		t.Fatalf("unexpected security event: %+v", event)
	}
	if len(event.Username) != 64 {
		t.Fatalf("unexpected username length: %d", len(event.Username))
	}
}

func TestListSecurityEventsIncludesAbnormalCount(t *testing.T) {
	model := &fakeAuditModel{rows: []model.AuditLogRow{{Id: 1, Action: ActionLoginSuccess, Result: 1, IP: "127.0.0.1", CreatedAt: 123}}}
	resp, err := List(context.Background(), model, 7, ActionLoginSuccess, 1, 20)
	if err != nil || resp.AbnormalCount != 2 || len(resp.List) != 1 || resp.Page.Total != 1 {
		t.Fatalf("unexpected response: %+v, %v", resp, err)
	}
	if _, err := List(context.Background(), model, 7, "INVALID-UPPERCASE", 1, 20); !errors.Is(err, ErrInvalidFilter) {
		t.Fatalf("invalid action should be rejected: %v", err)
	}
	if _, err := List(context.Background(), model, 7, "", 1, 101); !errors.Is(err, ErrInvalidFilter) {
		t.Fatalf("oversized page should be rejected: %v", err)
	}
}
