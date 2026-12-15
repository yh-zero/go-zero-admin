package exportcsv

import (
	"errors"
	"fmt"
	"testing"
)

func TestIsLimitError(t *testing.T) {
	for _, limit := range []error{ErrTooManyRows, ErrTooManyBytes} {
		if !IsLimitError(limit) || !IsLimitError(fmt.Errorf("导出失败: %w", limit)) {
			t.Fatal("行数和字节上限应识别为预期的业务错误")
		}
		if IsLimitError(errors.New(limit.Error())) || IsLimitError(fmt.Errorf("生成失败: %v，回滚失败: %w", limit, errors.New("rollback"))) {
			t.Fatal("不能按文本识别导出上限或忽略回滚失败")
		}
	}
}

func TestSafe(t *testing.T) {
	for input, expected := range map[string]string{
		"=1+1": "'=1+1", "+cmd": "'+cmd", "-1": "'-1", "@x": "'@x", "plain": "plain", "中文": "中文",
		"  =1": "'  =1", " \t@x": "' \t@x", "\n+cmd": "'\n+cmd", "\r": "'\r", "  ": "  ", "": "",
	} {
		if got := Safe(input); got != expected {
			t.Fatalf("Safe(%q)=%q, want %q", input, got, expected)
		}
	}
}
