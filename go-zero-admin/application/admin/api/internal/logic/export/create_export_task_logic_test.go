package export

import (
	"strings"
	"testing"

	"go-zero-admin/pkg/exportcsv"
)

func TestValidExportParams(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  bool
	}{
		{"空参数", "", true},
		{"对象", "{\"username\":\"admin\"}", true},
		{"空值", "null", false},
		{"数组", "[]", false},
		{"字符串", "\"admin\"", false},
		{"多字节超限", `{"x":"` + strings.Repeat("中", 1363) + `"}`, false},
		{"非法 JSON", "not-json", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := exportcsv.ValidTaskParams(tc.input); got != tc.want {
				t.Fatalf("exportcsv.ValidTaskParams(%q)=%v, want %v", tc.input, got, tc.want)
			}
		})
	}
}
