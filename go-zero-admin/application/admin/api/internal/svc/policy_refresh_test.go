package svc

import (
	"context"
	"errors"
	"testing"

	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/pkg/casbinauth"
	"google.golang.org/grpc"
)

type fakeCasbinService struct {
	resp *adminpb.ListPoliciesResponse
	err  error
}

func (f *fakeCasbinService) ListPolicies(context.Context, *adminpb.ListPoliciesRequest, ...grpc.CallOption) (*adminpb.ListPoliciesResponse, error) {
	return f.resp, f.err
}

func TestRefreshPoliciesPublishesCompleteSnapshot(t *testing.T) {
	holder, err := casbinauth.NewHolder(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &ServiceContext{Enforcer: holder, CasbinRpc: &fakeCasbinService{resp: &adminpb.ListPoliciesResponse{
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
	allowed, err := s.Enforcer.Enforce("user:1", "dept:1", "/v1/sys/profile", "GET")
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
		if allowed, err := s.Enforcer.Enforce("user:1", "dept:1", "/v1/sys/profile", "GET"); err != nil || allowed {
			t.Fatalf("迟到版本恢复了撤销的授权: %v %v", allowed, err)
		}
	}
}

func TestRefreshPoliciesFailureKeepsPreviousSnapshot(t *testing.T) {
	holder, err := casbinauth.NewHolder(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &ServiceContext{Enforcer: holder, CasbinRpc: &fakeCasbinService{err: errors.New("rpc unavailable")}}
	s.policyState.Store(&policySnapshotData{revision: 5, generatedAt: 50, loadedAt: 60})
	if err := s.refreshPoliciesContext(t.Context()); err == nil {
		t.Fatal("预期读取策略失败")
	}
	revision, generatedAt, loadedAt := s.PolicySnapshot()
	if revision != 5 || generatedAt != 50 || loadedAt != 60 {
		t.Fatalf("失败时不应覆盖旧快照: %d/%d/%d", revision, generatedAt, loadedAt)
	}
}
