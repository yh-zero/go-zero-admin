package access

import (
	"errors"
	"testing"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRequireOwner(t *testing.T) {
	if err := RequireOwner(1, 1, func() (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		id    int64
		owner int64
		ok    bool
		err   error
	}{
		{"无效资源", 0, 1, true, nil},
		{"无效归属", 1, 0, true, nil},
		{"越权资源", 1, 1, false, nil},
		{"查询失败", 1, 1, false, errors.New("database unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := RequireOwner(tc.id, tc.owner, func() (bool, error) { return tc.ok, tc.err })
			if tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("应保留查询错误: %v", err)
			}
			if tc.err == nil && !errors.Is(err, sqlx.ErrNotFound) {
				t.Fatalf("应按不存在处理: %v", err)
			}
		})
	}
}

func TestRequireDepartment(t *testing.T) {
	if err := RequireDepartment(1, func() (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	if err := RequireDepartment(0, func() (bool, error) { return true, nil }); !errors.Is(err, sqlx.ErrNotFound) {
		t.Fatalf("无效部门应按不存在处理: %v", err)
	}
	if err := RequireDepartment(1, func() (bool, error) { return false, nil }); !errors.Is(err, sqlx.ErrNotFound) {
		t.Fatalf("无效部门应按不存在处理: %v", err)
	}
}
