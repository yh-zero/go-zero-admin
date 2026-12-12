package logsafe

import "testing"

func TestCacheFailuresKeepKeysOutOfLogs(t *testing.T) {
	for _, prefix := range []string{"failed to clear cache with keys: ", "failed to set timer for key: ", "retried but failed to clear cache with keys: "} {
		if event := safeCacheEvent(prefix + "fixture"); event != "cache operation failed; sensitive details omitted" {
			t.Fatal("缓存错误未脱敏")
		}
	}
	if safeCacheEvent("normal") != "normal" {
		t.Fatal("普通日志被改写")
	}
}
