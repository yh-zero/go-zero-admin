package tenant

import (
	"testing"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/tenant/rpc/tenantpb"
)

func TestTenantInstanceContract(t *testing.T) {
	validator := svc.NewValidator()
	for _, instance := range []string{"", "bad-id", "b86ace28-0ed4-11f1-8d80-0242ac120002", "97839a4a-3940-4c0f-8296-3acd68300d02"} {
		valid := len(instance) == 36
		for _, req := range []any{&types.TenantActionReq{Id: 1, InstanceId: instance}, &types.DeleteTenantReq{Id: 1, InstanceId: instance, ConfirmSlug: "demo"}} {
			if err := validator.StructCtx(t.Context(), req); (err == nil) != valid {
				t.Fatalf("实例字段校验不符 %T: %v", req, err)
			}
		}
		if valid && mapTenantInfo(&tenantpb.TenantInfo{Id: 1, InstanceId: instance}).InstanceId != instance {
			t.Fatal("响应丢失实例标识")
		}
	}
}
