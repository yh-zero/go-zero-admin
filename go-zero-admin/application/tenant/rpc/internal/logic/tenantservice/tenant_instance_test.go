package tenantservicelogic

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/tenant/rpc/internal/model"
	"go-zero-admin/application/tenant/rpc/internal/svc"
	"go-zero-admin/application/tenant/rpc/tenantpb"
	"go-zero-admin/pkg/xerr"
)

func TestRecreatedTenantRejectsLateActions(t *testing.T) {
	dsn, host := os.Getenv("GOZERO_TENANT_TEST_DSN"), os.Getenv("GOZERO_TENANT_TEST_REDIS")
	if dsn == "" || host == "" {
		t.Skip("需要隔离的 GOZERO_TENANT_TEST_DSN 和 GOZERO_TENANT_TEST_REDIS")
	}
	sqlx.DisableLog()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal("无法打开隔离库")
	}
	defer db.Close()
	ctx := t.Context()
	cfg := cache.CacheConf{{RedisConf: redis.RedisConf{Host: host, Type: "node"}, Weight: 100}}
	registry := model.NewTenantRegistryModel(sqlx.NewSqlConnFromDB(db), cfg)
	s := &svc.ServiceContext{TenantRegistryModel: registry, Redis: redis.MustNewRedis(cfg[0].RedisConf)}
	s.Config.Tenant.DomainSuffix = "example.test"
	s.Config.Tenant.StateDir = t.TempDir()
	slug := "test-" + uuid.NewString()[:12]
	old := &model.TenantRegistry{Slug: slug, Domain: slug + ".example.test", ComposeProject: "gozero-t-" + slug, Status: "creating", InstanceId: uuid.NewString()}
	result, err := registry.Insert(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec("DELETE FROM tenant_registry WHERE slug=?", slug); err != nil {
			t.Error(err)
		}
	}()
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	old.Id = uint64(id)
	if _, err = db.Exec("UPDATE tenant_registry SET updated_at=NOW()-INTERVAL 11 MINUTE WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	candidates, err := registry.StaleCreations(ctx, old.Id-1, 1)
	if err != nil || len(candidates) != 1 || candidates[0].InstanceId != old.InstanceId {
		t.Fatal("未识别中断的创建任务", err)
	}
	_, release, err := lockInstance(ctx, s, candidates[0])
	if err != nil {
		t.Fatal(err)
	}
	reconcileCreation(ctx, s, candidates[0])
	release()
	check := func(instance, status string) {
		t.Helper()
		current, err := registry.FindFresh(ctx, old.Id)
		if err != nil || current.InstanceId != instance || current.Status != status || current.DeletedAt.Valid || current.CurrentStep != "" {
			t.Fatalf("登记状态不符，预期 %s，错误 %v", status, err)
		}
	}
	check(old.InstanceId, "creating")
	reconcileCreation(ctx, s, candidates[0])
	check(old.InstanceId, "error")
	old.Status = "error"
	if err = markTenantDeleting(ctx, s, old); err != nil {
		t.Fatal(err)
	}
	if err = registry.FinishDelete(ctx, old); err != nil {
		t.Fatal(err)
	}
	next := *old
	next.InstanceId = uuid.NewString()
	if err = registry.Revive(ctx, old, &next); err != nil {
		t.Fatal(err)
	}
	if err = registry.Revive(ctx, old, &next); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("重复重建应被拒绝", err)
	}
	if _, unlock, err := lockInstance(ctx, s, candidates[0]); err == nil {
		unlock()
		t.Fatal("加锁前租户已更换，必须拒绝旧实例")
	}
	reconcileCreation(ctx, s, candidates[0])
	if err = registry.FinishDelete(ctx, old); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("旧删除覆盖了新实例", err)
	}
	old.Status = "creating"
	if err = registry.SetState(ctx, old, "active", "", true); !errors.Is(err, model.ErrNotFound) {
		t.Fatal("旧状态覆盖了新实例", err)
	}
	_ = registry.SetStep(ctx, old, "init_db")
	assertOldActionsRejected(t, s, id, slug, old.InstanceId, xerr.NOT_FOUND)
	check(next.InstanceId, "creating")
	fresh, err := registry.FindSlugFresh(ctx, slug)
	if err != nil || fresh.InstanceId != next.InstanceId {
		t.Fatal("按标识读取到了旧登记", err)
	}
	if _, unlock, err := managedTenant(ctx, s, &tenantpb.Actor{UserID: 1}, id, next.InstanceId); err != nil {
		t.Fatal(err)
	} else {
		unlock()
	}
}

func TestMissingInstanceRejected(t *testing.T) {
	for _, id := range []string{"", "invalid"} {
		assertOldActionsRejected(t, &svc.ServiceContext{}, 1, "test", id, xerr.REQUEST_PARAM_ERROR)
	}
}

func TestTenantLifecycleLockSurvivesLostRedisLease(t *testing.T) {
	old := model.TenantRegistry{Id: 7, Slug: "demo", InstanceId: uuid.NewString()}
	registry := &uncertainRegistry{current: old}
	s := &svc.ServiceContext{TenantRegistryModel: registry}
	dir := t.TempDir()
	s.Config.Tenant.StateDir = dir
	// 模拟旧任务仍在操作共享卷、Redis 已不再持锁。所有入口都必须在访问 Redis 前拒绝并发。
	held, err := lockTenantState(dir, old.Slug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() })
	assertOldActionsRejected(t, s, 7, old.Slug, old.InstanceId, 400)
	reconcileCreation(t.Context(), s, model.CreationCandidate{Id: old.Id, Slug: old.Slug, InstanceId: old.InstanceId})
	other, err := lockTenantState(dir, "another")
	if err != nil {
		t.Fatal("不应阻塞其他租户", err)
	}
	_ = other.Close()
	if err = held.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := lockTenantState(dir, old.Slug)
	if err != nil {
		t.Fatal("释放后应能复用原锁文件", err)
	}
	defer next.Close()
	registry.current.InstanceId = uuid.NewString()
	assertOldActionsRejected(t, s, 7, old.Slug, old.InstanceId, xerr.NOT_FOUND)
}

func TestRemoveTenantEnvPreservesReplacement(t *testing.T) {
	s := &svc.ServiceContext{}
	s.Config.Tenant.StateDir = t.TempDir()
	old := model.TenantRegistry{Slug: "demo", InstanceId: uuid.NewString()}
	next := old
	next.InstanceId = uuid.NewString()
	path := tenantEnvPath(s, &next)
	data := "TENANT_SLUG=demo\nTENANT_INSTANCE_ID=" + next.InstanceId + "\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removeTenantEnv(s, &old); err == nil {
		t.Fatal("旧任务未拒绝清理新实例配置")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != data {
		t.Fatal("新实例配置已被改写", err)
	}
	if err := removeTenantEnv(s, &next); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("当前实例配置未清理", err)
	}
	if err := removeTenantEnv(s, &next); err != nil {
		t.Fatal("重复清理应幂等", err)
	}
}

func assertOldActionsRejected(t *testing.T, s *svc.ServiceContext, id int64, slug, instance string, want uint32) {
	t.Helper()
	ctx := t.Context()
	actor := &tenantpb.Actor{UserID: 1}
	_, start := NewStartTenantLogic(ctx, s).StartTenant(&tenantpb.StartTenantRequest{Actor: actor, TenantID: id, InstanceId: instance})
	_, stop := NewStopTenantLogic(ctx, s).StopTenant(&tenantpb.StopTenantRequest{Actor: actor, TenantID: id, InstanceId: instance})
	_, reset := NewResetTenantAdminLogic(ctx, s).ResetTenantAdmin(&tenantpb.ResetTenantAdminRequest{Actor: actor, TenantID: id, InstanceId: instance})
	_, del := NewDeleteTenantLogic(ctx, s).DeleteTenant(&tenantpb.DeleteTenantRequest{Actor: actor, TenantID: id, InstanceId: instance, ConfirmSlug: slug})
	for _, err := range []error{start, stop, reset, del} {
		if e, ok := xerr.AsCodeError(err); !ok || e.GetErrCode() != want {
			t.Fatalf("错误不符 %v", err)
		}
	}
}

func TestInstanceOwnership(t *testing.T) {
	legacy := "b86ace28-0ed4-11f1-8d80-0242ac120002"
	current, other := uuid.NewString(), uuid.NewString()
	if !matchesBucketInstance(legacy, nil) || matchesBucketInstance(current, nil) || matchesBucketInstance(current, &other) || !matchesBucketInstance(current, &current) || matchesBucketInstance(legacy, &other) {
		t.Fatal("桶归属不符")
	}
	oldEnv := []byte("TENANT_SLUG=demo\nMYSQL_ROOT_PASSWORD=\n")
	env := []byte("TENANT_SLUG=demo\nTENANT_INSTANCE_ID=" + current + "\n")
	tenant := &model.TenantRegistry{Slug: "demo", InstanceId: legacy}
	if !matchesTenantEnv(oldEnv, tenant) || matchesTenantEnv(env, tenant) {
		t.Fatal("旧实例环境判定错误")
	}
	tenant.InstanceId = current
	if matchesTenantEnv(oldEnv, tenant) || !matchesTenantEnv(env, tenant) {
		t.Fatal("新实例环境判定错误")
	}
}

func TestCreationReconciliation(t *testing.T) {
	for _, tc := range []struct {
		ready  int64
		probe  error
		status string
	}{{0, nil, "error"}, {1, errors.New("未就绪"), "error"}, {1, nil, "active"}} {
		spy := &tenantStateSpy{}
		calls := 0
		finishCreation(context.Background(), &svc.ServiceContext{TenantRegistryModel: spy}, &model.TenantRegistry{AdminAccountReady: tc.ready}, func() error { calls++; return tc.probe }, func(context.Context, *svc.ServiceContext, *model.TenantRegistry, bool) error { return nil })
		if calls != int(tc.ready) || spy.status != tc.status {
			t.Fatalf("核对次数 %d 状态 %s", calls, spy.status)
		}
	}
}
