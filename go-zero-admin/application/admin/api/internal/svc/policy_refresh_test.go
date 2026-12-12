package svc

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"google.golang.org/grpc"
)

type fakeCasbinService struct {
	calls atomic.Int32
	resp  *adminpb.ListPoliciesResponse
	err   error
}

func (f *fakeCasbinService) ListPolicies(context.Context, *adminpb.ListPoliciesRequest, ...grpc.CallOption) (*adminpb.ListPoliciesResponse, error) {
	f.calls.Add(1)
	return f.resp, f.err
}

func TestPolicyForRevision(t *testing.T) {
	client := &fakeCasbinService{resp: &adminpb.ListPoliciesResponse{Revision: 6}}
	s := &ServiceContext{CasbinRpc: client}
	previous, err := NewPolicy(&adminpb.ListPoliciesResponse{Revision: 5})
	if err != nil {
		t.Fatal(err)
	}
	s.policyState.Store(previous)
	for _, rev := range []int64{0, 4} {
		if policy, err := s.PolicyForRevision(t.Context(), rev); err == nil || policy != nil {
			t.Fatal("缺失或过期的身份版本必须拒绝")
		}
	}
	if policy, err := s.PolicyForRevision(t.Context(), 5); err != nil || policy != previous || client.calls.Load() != 0 {
		t.Fatal("当前版本不应拉取策略")
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if policy, err := s.PolicyForRevision(t.Context(), 6); err != nil || policy == nil || policy.revision != 6 {
				t.Errorf("未获得目标版本: %v", err)
			}
		})
	}
	wg.Wait()
	if client.calls.Load() != 1 {
		t.Fatalf("同版本拉取了 %d 次策略", client.calls.Load())
	}
	if policy, err := s.PolicyForRevision(t.Context(), 7); err == nil || policy != nil {
		t.Fatal("回源仍为旧版本时必须拒绝")
	}
	client.err = errors.New("rpc unavailable")
	if policy, err := s.PolicyForRevision(t.Context(), 7); !errors.Is(err, client.err) || policy != nil {
		t.Fatal("不能忽略策略回源失败")
	}
}

func TestRefreshPoliciesPublishesCompleteSnapshot(t *testing.T) {
	s := &ServiceContext{CasbinRpc: &fakeCasbinService{resp: &adminpb.ListPoliciesResponse{
		Revision: 7, GeneratedAt: 123,
		Rules: []*adminpb.PolicyRule{{Ptype: "p", V0: "super_admin", V1: "*", V2: "/v1/sys/profile", V3: "GET"}, {Ptype: "g", V0: "user:1", V1: "super_admin", V2: "dept:1"}},
	}}}
	if err := s.refreshPoliciesContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	revision, generatedAt, loadedAt := s.PolicySnapshot()
	if revision != 7 || generatedAt != 123 || loadedAt <= 0 {
		t.Fatalf("策略快照未完整刷新: %d/%d/%d", revision, generatedAt, loadedAt)
	}
	allowed, err := s.policyState.Load().Enforce("user:1", "dept:1", "/v1/sys/profile", "GET")
	if err != nil || !allowed {
		t.Fatalf("刷新后的策略未生效: allowed=%v err=%v", allowed, err)
	}
	client := s.CasbinRpc.(*fakeCasbinService)
	client.resp = &adminpb.ListPoliciesResponse{Revision: 8, Rules: []*adminpb.PolicyRule{nil}}
	if err := s.refreshPoliciesContext(t.Context()); err == nil {
		t.Fatal("无效的新版本必须拒绝")
	}
	if revision, _, _ := s.PolicySnapshot(); revision != 7 {
		t.Fatal("无效快照覆盖了当前版本")
	}
	client.resp = &adminpb.ListPoliciesResponse{Revision: 8, GeneratedAt: 124}
	if err := s.refreshPoliciesContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, stale := range []int64{7, 8} {
		client.resp = &adminpb.ListPoliciesResponse{Revision: stale, Rules: []*adminpb.PolicyRule{{Ptype: "p", V0: "user:1", V1: "*", V2: "/v1/sys/profile", V3: "GET"}}}
		if err := s.refreshPoliciesContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if allowed, err := s.policyState.Load().Enforce("user:1", "dept:1", "/v1/sys/profile", "GET"); err != nil || allowed {
			t.Fatalf("迟到版本恢复了撤销的授权: %v %v", allowed, err)
		}
	}
}

func TestRefreshPoliciesFailureKeepsPreviousSnapshot(t *testing.T) {
	s := &ServiceContext{CasbinRpc: &fakeCasbinService{err: errors.New("rpc unavailable")}}
	s.policyState.Store(&Policy{revision: 5, generatedAt: 50, loadedAt: 60})
	if err := s.refreshPoliciesContext(t.Context()); err == nil {
		t.Fatal("预期读取策略失败")
	}
	revision, generatedAt, loadedAt := s.PolicySnapshot()
	if revision != 5 || generatedAt != 50 || loadedAt != 60 {
		t.Fatalf("失败时不应覆盖旧快照: %d/%d/%d", revision, generatedAt, loadedAt)
	}
}

func TestPolicyForRevisionPinsRulesAcrossConcurrentRefresh(t *testing.T) {
	client := &fakeCasbinService{resp: &adminpb.ListPoliciesResponse{Revision: 1}}
	s := &ServiceContext{CasbinRpc: client}
	request, err := s.PolicyForRevision(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}

	// 在身份版本校验之后、路由鉴权之前发布新增授权，旧身份不能借用新权限。
	client.resp = &adminpb.ListPoliciesResponse{Revision: 3, Rules: []*adminpb.PolicyRule{
		{Ptype: "p", V0: "user:1", V1: "dept:1", V2: "/v1/sys/user/create", V3: "POST"},
	}}
	done := make(chan error, 1)
	go func() {
		policy, err := s.PolicyForRevision(t.Context(), 2)
		if err == nil || policy != nil {
			done <- errors.New("刷新超过目标版本时必须拒绝")
			return
		}
		done <- nil
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if policy, err := s.PolicyForRevision(t.Context(), 1); err == nil || policy != nil {
		t.Fatal("不能为新请求返回已过期版本")
	}
	latest, err := s.PolicyForRevision(t.Context(), 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		policy *Policy
		want   bool
	}{{request, false}, {latest, true}} {
		allowed, err := tc.policy.Enforce("user:1", "dept:1", "/v1/sys/user/create", "POST")
		if err != nil || allowed != tc.want {
			t.Fatalf("版本 %d 使用了错误的策略: %v %v", tc.policy.revision, allowed, err)
		}
	}
}
