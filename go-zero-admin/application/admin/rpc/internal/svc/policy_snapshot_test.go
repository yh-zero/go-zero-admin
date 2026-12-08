package svc

import (
	"context"
	"sync"
	"testing"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/casbinauth"
)

type policyTestSource struct {
	model.CasbinRuleModel
	version int64
	rules   []casbinauth.PolicyRule
}

func (s *policyTestSource) CurrentRevision(context.Context) (int64, error) { return s.version, nil }
func (s *policyTestSource) ReadPolicySnapshot(context.Context) (int64, []casbinauth.PolicyRule, error) {
	return s.version, s.rules, nil
}

func TestRPCReconcilesCommittedRevocationWithoutNotification(t *testing.T) {
	holder, err := casbinauth.NewHolder(nil)
	if err != nil {
		t.Fatal(err)
	}
	source := &policyTestSource{version: 1, rules: []casbinauth.PolicyRule{{Ptype: "p", V0: "user:1", V1: "*", V2: "/report", V3: "GET"}}}
	s := &ServiceContext{Enforcer: holder, CasbinRuleModel: source, SysPolicyStateModel: source}
	if err := s.refreshPolicies(t.Context()); err != nil {
		t.Fatal(err)
	}
	source.version, source.rules = 2, []casbinauth.PolicyRule{{Ptype: "bad"}}
	if err := s.refreshPolicies(t.Context()); err == nil {
		t.Fatal("畸形快照应被拒绝")
	}
	if rev, _ := s.PolicySnapshot(); rev != 1 {
		t.Fatalf("坏版本覆盖了旧快照: %d", rev)
	}
	if allowed, err := holder.Enforce("user:1", "dept:1", "/report", "GET"); err != nil || !allowed {
		t.Fatal("旧权限应完整保留")
	}
	source.rules = nil
	if err := s.refreshPolicies(t.Context()); err != nil {
		t.Fatal(err)
	}
	source.version, source.rules = 1, []casbinauth.PolicyRule{{Ptype: "p", V0: "user:1", V1: "*", V2: "/report", V3: "GET"}}
	rows, rev, _, err := s.Policies(t.Context())
	if err != nil || rev != 2 || len(rows) != 0 {
		t.Fatalf("传输的规则与已安装版本不一致: revision=%d count=%d err=%v", rev, len(rows), err)
	}
	if allowed, err := holder.Enforce("user:1", "dept:1", "/report", "GET"); err != nil || allowed {
		t.Fatal("旧版本恢复了撤权")
	}
}

func TestPolicySnapshotConcurrentReadWrite(t *testing.T) {
	s := &ServiceContext{}
	s.policyState.Store(&policySnapshotData{})
	var wg sync.WaitGroup
	for i := 1; i <= 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s.policyState.Store(&policySnapshotData{revision: int64(i), generatedAt: int64(i)})
		}(i)
		revision, generatedAt := s.PolicySnapshot()
		if revision != generatedAt {
			t.Fatalf("读取到不一致的策略快照: %d/%d", revision, generatedAt)
		}
	}
	wg.Wait()
}
