package casbinauth

import (
	"fmt"
	"testing"
)

func BenchmarkAdminAuthorization(b *testing.B) {
	rules := []PolicyRule{{Ptype: "g", V0: "user:7", V1: "operator", V2: "dept:1"}}
	for i := range 64 {
		rules = append(rules, PolicyRule{
			Ptype: "p", V0: "operator", V1: "dept:1", V2: fmt.Sprintf("/resource/%d/:id", i), V3: "GET",
		})
	}
	b.Run("Load64", func(b *testing.B) {
		for b.Loop() {
			if _, err := NewHolder(rules); err != nil {
				b.Fatal(err)
			}
		}
	})
	holder, err := NewHolder(rules)
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name, dept string
		allow      bool
	}{
		{"AllowLast", "dept:1", true},
		{"DenyOtherDept", "dept:2", false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				ok, err := holder.Enforce("user:7", tc.dept, "/resource/63/8", "GET")
				if err != nil || ok != tc.allow {
					b.Fatalf("鉴权结果异常，允许 %v，错误 %v", ok, err)
				}
			}
		})
	}
}
