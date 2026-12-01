package tenantservicelogic

import (
	"context"
	"errors"
	"testing"

	"go-zero-admin/application/tenant/rpc/internal/model"
	"go-zero-admin/application/tenant/rpc/internal/svc"
)

type tenantStateSpy struct {
	model.TenantRegistryModel
	status string
	err    error
}

func (s *tenantStateSpy) SetState(_ context.Context, _ *model.TenantRegistry, status, _ string, _ bool) error {
	s.status = status
	return s.err
}

func TestMarkTenantDeletingBeforeResourceCleanup(t *testing.T) {
	spy := &tenantStateSpy{}
	tenant := &model.TenantRegistry{Id: 1, Status: "active", AdminAccountReady: 1}
	if err := markTenantDeleting(context.Background(), &svc.ServiceContext{TenantRegistryModel: spy}, tenant); err != nil {
		t.Fatal(err)
	}
	if spy.status != "deleting" || tenant.Status != "deleting" {
		t.Fatalf("删除前状态未进入 deleting: %s/%s", spy.status, tenant.Status)
	}
	spy.err = errors.New("database unavailable")
	if err := markTenantDeleting(context.Background(), &svc.ServiceContext{TenantRegistryModel: spy}, tenant); err == nil {
		t.Fatal("状态写入失败时不应继续删除资源")
	}
}
