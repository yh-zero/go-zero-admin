package svc

import (
	"sync"
	"testing"
)

func TestPolicySnapshotConcurrentReadWrite(t *testing.T) {
	s := &ServiceContext{}
	s.policyState.Store(&policySnapshotData{})
	var wg sync.WaitGroup
	for i := 1; i <= 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s.policyState.Store(&policySnapshotData{revision: int64(i), generatedAt: int64(i), loadedAt: int64(i)})
		}(i)
		revision, generatedAt, loadedAt := s.PolicySnapshot()
		if revision != generatedAt || generatedAt != loadedAt {
			t.Fatalf("读取到不一致的策略快照: %d/%d/%d", revision, generatedAt, loadedAt)
		}
	}
	wg.Wait()
}
