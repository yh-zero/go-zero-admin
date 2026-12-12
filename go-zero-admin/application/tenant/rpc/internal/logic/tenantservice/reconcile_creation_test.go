package tenantservicelogic

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go-zero-admin/application/tenant/rpc/internal/model"
	"go-zero-admin/application/tenant/rpc/internal/svc"
)

type uncertainRegistry struct {
	model.TenantRegistryModel
	current model.TenantRegistry
	cancel  context.CancelFunc
	readErr error
}

func (m *uncertainRegistry) SetState(ctx context.Context, _ *model.TenantRegistry, status, _ string, _ bool) error {
	if status == "active" {
		m.cancel()
		return context.Canceled
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.current.Status = status
	return nil
}

func (m *uncertainRegistry) FindFresh(ctx context.Context, _ uint64) (*model.TenantRegistry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &m.current, m.readErr
}

func TestPublishTenantUncertainCommit(t *testing.T) {
	for _, tc := range []struct {
		name                                            string
		committed, replaced, readFailed, withdrawFailed bool
		routes, status                                  string
	}{
		{"已提交，仅响应丢失", true, false, false, false, "+", "active"},
		{"未提交，撤除后置错", false, false, false, false, "+-", "error"},
		{"撤除未确认，保留创建态", false, false, false, true, "+-", "creating"},
		{"无法读取登记，先撤除路由", false, false, true, false, "+-", "error"},
		{"实例已替换，禁止撤路由", false, true, false, false, "+", "creating"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tenant := model.TenantRegistry{Id: 1, InstanceId: uuid.NewString(), Status: "creating", AdminAccountReady: 1}
			registry := &uncertainRegistry{current: tenant, cancel: cancel}
			if tc.committed {
				registry.current.Status = "active"
			}
			if tc.replaced {
				registry.current.InstanceId = uuid.NewString()
			}
			if tc.readFailed {
				registry.readErr = errors.New("不可用")
			}
			var calls string
			err := publishTenant(ctx, &svc.ServiceContext{TenantRegistryModel: registry}, &tenant, func(routeCtx context.Context, _ *svc.ServiceContext, _ *model.TenantRegistry, enable bool) error {
				if enable {
					calls += "+"
					return nil
				}
				calls += "-"
				if _, ok := routeCtx.Deadline(); !ok || routeCtx.Err() != nil || ctx.Err() == nil {
					t.Fatal("撤除必须有独立超时")
				}
				if tc.withdrawFailed {
					return errors.New("撤除失败")
				}
				return nil
			})
			if (err == nil) != tc.committed || calls != tc.routes || registry.current.Status != tc.status {
				t.Fatalf("错误 %v，路由 %s，状态 %s", err, calls, registry.current.Status)
			}
		})
	}
}

func TestReconcileWithdrawsBeforeWritingFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tenant := &model.TenantRegistry{Status: "creating", AdminAccountReady: 1}
	for _, fail := range []bool{true, false} {
		spy := &tenantStateSpy{status: "creating"}
		removed := false
		finishCreation(ctx, &svc.ServiceContext{TenantRegistryModel: spy}, tenant, func() error { cancel(); return context.Canceled }, func(cleanup context.Context, _ *svc.ServiceContext, _ *model.TenantRegistry, enable bool) error {
			if enable || cleanup.Err() != nil || spy.status != "creating" {
				t.Fatal("未在置错前撤除路由")
			}
			removed = true
			if fail {
				return errors.New("撤除失败")
			}
			return nil
		})
		if !removed || (fail && spy.status != "creating") || (!fail && spy.status != "error") {
			t.Fatalf("撤回结果不符 %s", spy.status)
		}
	}
}
