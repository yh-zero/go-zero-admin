package exportservicelogic

import "testing"

func TestValidateExportProgress(t *testing.T) {
	if err := validateExportProgress(10000, 10000); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		total int64
		rows  int
	}{
		{"超过总数", 10001, 0},
		{"超过已读取行数", 10001, 10000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateExportProgress(tc.total, tc.rows); err == nil {
				t.Fatal("超过 10000 行必须拒绝，不能静默截断")
			}
		})
	}
}
