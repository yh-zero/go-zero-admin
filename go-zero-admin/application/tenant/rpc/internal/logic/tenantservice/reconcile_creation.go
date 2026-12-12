package tenantservicelogic

import (
	"context"
	"errors"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/tenant/rpc/internal/model"
	"go-zero-admin/application/tenant/rpc/internal/svc"
)

// NewCreationReconciler 由单个轮询协程调用。游标跳过仍持锁或暂时无法处理的记录，下一圈再核对。
func NewCreationReconciler(s *svc.ServiceContext) func(context.Context) bool {
	var after uint64
	return func(parent context.Context) bool {
		const batch = 16
		ctx, cancel := context.WithTimeout(parent, 45*time.Second)
		defer cancel()
		rows, err := s.TenantRegistryModel.StaleCreations(ctx, after, batch)
		if err != nil {
			logx.WithContext(ctx).Error("读取中断的租户创建任务失败")
			return false
		}
		for _, row := range rows {
			if ctx.Err() != nil {
				return false
			}
			after = row.Id
			reconcileCreation(ctx, s, row)
		}
		if len(rows) < batch {
			after = 0
		}
		return false
	}
}

func reconcileCreation(ctx context.Context, s *svc.ServiceContext, target model.CreationCandidate) {
	tenant, release, err := lockInstance(ctx, s, target)
	if err != nil {
		return
	}
	defer release()
	if tenant.Status != "creating" {
		return
	}
	probe, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// 不重放建库、初始化管理员、创建桶或启动容器。只有已初始化的实例才可能恢复路由。
	finishCreation(probe, s, tenant, func() error {
		return waitTenantReady(probe, s, tenant)
	}, routeTenant)
}

type tenantRoute func(context.Context, *svc.ServiceContext, *model.TenantRegistry, bool) error

func finishCreation(ctx context.Context, s *svc.ServiceContext, tenant *model.TenantRegistry, verify func() error, route tenantRoute) {
	if tenant.AdminAccountReady != 1 {
		// 该阶段尚未发布路由，不执行任何外部操作。
		_ = tenantFailure(s, tenant, "创建中断，管理员初始化未确认，请核查租户资源", nil)
		return
	}
	if err := verify(); err != nil {
		_ = withdrawTenant(ctx, s, tenant, route, "创建中断，服务未就绪，请核查后重新启用")
		return
	}
	_ = publishTenant(ctx, s, tenant, route)
}

// 调用者须持有当前实例的生命周期锁，且已将可重查的 creating 状态持久化。
func publishTenant(ctx context.Context, s *svc.ServiceContext, tenant *model.TenantRegistry, route tenantRoute) error {
	if err := route(ctx, s, tenant, true); err != nil {
		return withdrawTenant(ctx, s, tenant, route, "发布租户路由失败")
	}
	if err := s.TenantRegistryModel.SetState(ctx, tenant, "active", "", true); err == nil {
		return nil
	}
	// 提交后可能仅响应丢失或缓存失效失败。用新上下文读主库确认，不能撤除已确认成功的路由。
	check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	current, err := s.TenantRegistryModel.FindFresh(check, tenant.Id)
	if errors.Is(err, sqlx.ErrNotFound) || (err == nil && (current.DeletedAt.Valid || current.InstanceId != tenant.InstanceId || current.ComposeProject != tenant.ComposeProject || current.Domain != tenant.Domain || current.Slug != tenant.Slug)) {
		logx.Errorf("租户 %d 登记已更换，停止操作路由", tenant.Id)
		return xerr.NewErrCode(xerr.NOT_FOUND)
	}
	if err == nil && current.Status == "active" && current.AdminAccountReady == 1 {
		logx.Errorf("租户 %d 启用写入返回异常，已核实提交成功", tenant.Id)
		return nil
	}
	return withdrawTenant(ctx, s, tenant, route, "保存租户就绪状态失败")
}

func withdrawTenant(ctx context.Context, s *svc.ServiceContext, tenant *model.TenantRegistry, route tenantRoute, message string) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := route(cleanup, s, tenant, false); err != nil {
		logx.Errorf("租户 %d 未确认路由已撤除，保留登记供再次核对", tenant.Id)
		return xerr.NewErrCodeMsg(xerr.SERVER_COMMON_ERROR, "租户路由撤除未确认，请核查后重试")
	}
	return tenantFailure(s, tenant, message, nil)
}
