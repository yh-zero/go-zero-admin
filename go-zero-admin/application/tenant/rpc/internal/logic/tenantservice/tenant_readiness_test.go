package tenantservicelogic

import "testing"

func TestTenantAPIReady(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"code":200,"result":{"ready":true}}`, true},
		{`{"code":200,"result":{"ready":false}}`, false},
		{`{"code":200}`, false}, {`{"code":503,"result":{"ready":true}}`, false},
		{`<html>unavailable</html>`, false},
	} {
		if got := tenantAPIReady([]byte(tc.body)); got != tc.want {
			t.Errorf("租户就绪响应 %q: got %t want %t", tc.body, got, tc.want)
		}
	}
}
