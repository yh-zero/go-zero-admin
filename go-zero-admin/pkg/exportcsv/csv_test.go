package exportcsv

import "testing"

func TestSafe(t *testing.T) {
	for input, expected := range map[string]string{"=1+1": "'=1+1", "+cmd": "'+cmd", "-1": "'-1", "@x": "'@x", "plain": "plain", "中文": "中文"} {
		if got := Safe(input); got != expected {
			t.Fatalf("Safe(%q)=%q, want %q", input, got, expected)
		}
	}
}
