package securityevent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
)

type fakeAuditModel struct {
	model.SysAuditLogModel
	inserted            []model.SysAuditLog
	rows                []model.AuditLogRow
	listErr, summaryErr error
}

func (f *fakeAuditModel) InsertEvent(_ context.Context, data *model.SysAuditLog, at int64) error {
	if at <= 0 || at != data.CreatedAt.Unix() {
		return errors.New("发生时间不匹配")
	}
	f.inserted = append(f.inserted, *data)
	return nil
}

func (f *fakeAuditModel) ListAuditLogPage(_ context.Context, filter model.AuditLogListFilter, page, size int64) ([]*model.AuditLogRow, int64, error) {
	if filter.Action == ActionAbnormalLogin {
		return nil, 2, f.summaryErr
	}
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	rows := make([]*model.AuditLogRow, 0, len(f.rows))
	for i := range f.rows {
		rows = append(rows, &f.rows[i])
	}
	total := int64(len(rows))
	first := min((page-1)*size, total)
	return rows[first:min(first+size, total)], total, nil
}

func (f *fakeAuditModel) WalkLoginHistory(_ context.Context, _ model.AuditLogListFilter, visit func(string, string) bool) error {
	for _, row := range f.rows {
		if !visit(row.IP, row.UserAgent) {
			break
		}
	}
	return nil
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
}

func TestListSecurityEventErrors(t *testing.T) {
	for _, tc := range []struct {
		audit  *fakeAuditModel
		action string
		size   int64
		want   uint32
	}{
		{&fakeAuditModel{}, "INVALID-UPPERCASE", 20, xerr.REQUEST_PARAM_ERROR},
		{&fakeAuditModel{}, "", 101, xerr.REQUEST_PARAM_ERROR},
		{&fakeAuditModel{listErr: fmt.Errorf("列表: %w", context.Canceled)}, "", 20, xerr.REQUEST_CANCELED},
		{&fakeAuditModel{summaryErr: context.DeadlineExceeded}, "", 20, xerr.REQUEST_TIMEOUT},
		{&fakeAuditModel{summaryErr: errors.New("统计失败")}, "", 20, xerr.DB_ERROR},
	} {
		resp, err := List(t.Context(), tc.audit, 7, tc.action, 1, tc.size)
		if ce, ok := xerr.AsCodeError(err); resp != nil || !ok || ce.GetErrCode() != tc.want {
			t.Errorf("安全事件查询应返回错误码 %d，实际 %v", tc.want, err)
		}
	}
}

func TestAbnormalLoginLookback(t *testing.T) {
	current := model.SysAuditLog{
		UserId: sql.NullInt64{Int64: 5, Valid: true}, CreatedAt: time.Now(),
		Ip: "192.0.2.1", UserAgent: "Windows Chrome/2 Edg/2",
	}
	for _, tc := range []struct {
		name      string
		count     int
		ip, agent string
		abnormal  bool
	}{
		{"首次登录", 0, "", "", false},
		{"仅第101条地址相同", 101, current.Ip, "Linux Firefox/1", false},
		{"仅最早设备相同", 513, "192.0.2.2", "Windows Chrome/1 Edg/1", false},
		{"同平台不同浏览器", 513, "192.0.2.2", "Windows Chrome/2", true},
		{"设备标识大小写不同", 1, "192.0.2.2", "windows chrome/2 edg/2", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			audit := &fakeAuditModel{rows: make([]model.AuditLogRow, tc.count)}
			if tc.count > 0 {
				audit.rows[tc.count-1] = model.AuditLogRow{IP: tc.ip, UserAgent: tc.agent}
			}
			got, err := abnormalLogin(t.Context(), audit, current, 30)
			if err != nil || got != tc.abnormal {
				t.Fatalf("异常登录判断为 %v，期望 %v，错误 %v", got, tc.abnormal, err)
			}
		})
	}
}

type historyAudit struct {
	fakeAuditModel
	started    chan struct{}
	release    chan struct{}
	historyErr error
	filters    []model.AuditLogListFilter
}

func (h *historyAudit) WalkLoginHistory(ctx context.Context, filter model.AuditLogListFilter, visit func(string, string) bool) error {
	h.filters = append(h.filters, filter)
	if len(h.filters) == 1 {
		close(h.started)
		select {
		case <-h.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if !visit("192.0.2.1", "Windows Firefox/1") {
		return nil
	}
	return h.historyErr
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
		{"历史查询中途超时", "192.0.2.2", "Linux Chrome/2", context.DeadlineExceeded, false},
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
			if len(audit.filters) != 1 || audit.filters[0].UserId != 5 || audit.filters[0].Module != Module || audit.filters[0].Action != ActionLoginSuccess ||
				audit.filters[0].EndTime < start || audit.filters[0].EndTime > end || audit.filters[0].StartTime != audit.filters[0].EndTime-30*86400 {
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
