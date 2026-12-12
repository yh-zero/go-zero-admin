package securityevent

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"go-zero-admin/application/admin/rpc/internal/model"
)

type fakeAuditModel struct {
	model.SysAuditLogModel
	inserted []model.SysAuditLog
	rows     []model.AuditLogRow
}

func (f *fakeAuditModel) InsertEvent(_ context.Context, data *model.SysAuditLog, at int64) error {
	if at <= 0 || at != data.CreatedAt.Unix() {
		return errors.New("发生时间不匹配")
	}
	f.inserted = append(f.inserted, *data)
	return nil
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
	queue := NewQueue(model, 0)
	ok := Submit(queue, Event{
		UserID: 1, Username: strings.Repeat("a", 100), Action: ActionLoginSuccess, Method: "POST",
		Path: "/v1/sys/auth/login", IP: "127.0.0.1", UserAgent: "test", Detail: "登录成功", Result: 1,
	})
	queue.Stop()
	if !ok || len(model.inserted) != 1 {
		t.Fatal("未写入安全事件")
	}
	event := model.inserted[0]
	if event.Module != Module || event.Action != ActionLoginSuccess || event.Params.Valid || event.UserId.Int64 != 1 || event.DeptId.Valid {
		t.Fatalf("unexpected security event: %+v", event)
	}
	if len(event.Username) != 64 {
		t.Fatalf("unexpected username length: %d", len(event.Username))
	}
}

func TestSecurityEventOperatorDepartment(t *testing.T) {
	for _, deptID := range []int64{0, 5} {
		audit := &fakeAuditModel{}
		queue := NewQueue(audit, 0)
		ok := Submit(queue, Event{UserID: 9, DeptID: &deptID, Action: ActionAdminUnlock, Result: 1})
		deptIDBefore := deptID
		deptID = 99
		queue.Stop()
		if !ok || len(audit.inserted) != 1 || audit.inserted[0].DeptId != (sql.NullInt64{Int64: deptIDBefore, Valid: true}) {
			t.Fatalf("安全事件未保留操作部门 %d", deptIDBefore)
		}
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

type historyAudit struct {
	fakeAuditModel
	started    chan struct{}
	release    chan struct{}
	historyErr error
	filters    []model.AuditLogListFilter
}

func (h *historyAudit) ListAuditLogPage(ctx context.Context, filter model.AuditLogListFilter, _, _ int64) ([]*model.AuditLogRow, int64, error) {
	h.filters = append(h.filters, filter)
	if len(h.filters) == 1 {
		close(h.started)
		select {
		case <-h.release:
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
	}
	return []*model.AuditLogRow{{IP: "192.0.2.1", UserAgent: "Windows Firefox/1"}}, 1, h.historyErr
}

func TestLoginHistoryNeverBlocksResponse(t *testing.T) {
	for _, tc := range []struct {
		name, ip, agent string
		historyErr      error
		alert           bool
	}{
		{"双重变化", "192.0.2.2", "Linux Chrome/2", nil, true},
		{"设备相同", "192.0.2.2", "Windows Firefox/2", nil, false},
		{"地址相同", "192.0.2.1", "Linux Chrome/2", nil, false},
		{"历史查询失败", "192.0.2.2", "Linux Chrome/2", errors.New("查询失败"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			audit := &historyAudit{started: make(chan struct{}), release: make(chan struct{}), historyErr: tc.historyErr}
			queue := NewQueue(audit, 30)
			start := time.Now().Unix()
			submitted := make(chan bool, 1)
			go func() {
				submitted <- Submit(queue, Event{UserID: 5, Action: ActionLoginSuccess, Result: 1, IP: tc.ip, UserAgent: tc.agent})
			}()
			select {
			case <-audit.started:
			case <-time.After(time.Second):
				close(audit.release)
				queue.Stop()
				t.Fatal("未查询登录历史")
			}
			select {
			case ok := <-submitted:
				if !ok {
					t.Error("登录记录未入队")
				}
			case <-time.After(200 * time.Millisecond):
				t.Error("登录在等待历史查询")
			}
			end := time.Now().Unix()
			close(audit.release)
			queue.Stop()
			rows := audit.inserted
			if len(audit.filters) != 1 || audit.filters[0].UserId != 5 || audit.filters[0].Action != ActionLoginSuccess || audit.filters[0].EndTime < start || audit.filters[0].EndTime > end {
				t.Fatal("历史查询时间或身份错误")
			}
			if tc.alert {
				if len(rows) != 2 || rows[0].Action != ActionAbnormalLogin || rows[0].CreatedAt != rows[1].CreatedAt {
					t.Fatal("未在登录写入前记录异常事件")
				}
				rows = rows[1:]
			}
			if len(rows) != 1 || rows[0].Action != ActionLoginSuccess || rows[0].CreatedAt.Unix() != audit.filters[0].EndTime {
				t.Fatal("登录记录或事件时间丢失")
			}
		})
	}
}
