package casbinauth

import (
	"strings"
	"testing"
)

func TestPolicyLoadIsStructuredAndAtomic(t *testing.T) {
	const role = "report,reviewer"
	roleGrant := PolicyRule{Ptype: "p", V0: role, V1: "*", V2: "/report", V3: "GET"}
	userGrant := PolicyRule{Ptype: "p", V0: "user:2", V1: "dept:3", V2: "/personal", V3: "GET"}
	member := PolicyRule{Ptype: "g", V0: "user:1", V1: role, V2: "dept:3"}
	holder, err := NewHolder([]PolicyRule{roleGrant, userGrant, member})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		user, path string
		want       bool
	}{
		{"user:1", "/report", true}, {"user:1", "/personal", false}, {"user:2", "/personal", true}, {"user:2", "/report", false},
	} {
		got, err := holder.Enforce(tc.user, "dept:3", tc.path, "GET")
		if err != nil || got != tc.want {
			t.Fatalf("%s %s: %v %v", tc.user, tc.path, got, err)
		}
	}
	for _, malformed := range []PolicyRule{
		{Ptype: "unknown"}, {Ptype: "p", V0: role, V2: "/report", V3: "GET"},
		{Ptype: "g", V0: "user:1", V1: role, V2: "dept:3", V3: "unexpected"},
		{Ptype: "g", V0: "user:1", V1: "User:2", V2: "*"},
		{Ptype: "p", V0: role, V1: "*", V2: "/report", V3: "GET", V5: "extra"},
	} {
		if err := holder.Swap([]PolicyRule{userGrant, malformed}); err == nil || !strings.Contains(err.Error(), "第 2 行") {
			t.Fatalf("畸形规则没有定位到行: %v", err)
		}
		allowed, source, _, err := holder.Explain("user:1", "dept:3", "/report", "GET")
		if err != nil || !allowed || source != role {
			t.Fatalf("旧快照或角色编码发生变化: %v %q %v", allowed, source, err)
		}
	}
}
