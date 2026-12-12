package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReadWorkflowStepRecordsAtMySQLBoundary(t *testing.T) {
	records := make([]WorkflowStepRecord, 32)
	for i := range records {
		records[i] = WorkflowStepRecord{Index: int64(i), Status: "succeeded", Usage: &WorkflowStepUsage{Scope: "chat", TotalTokens: 13}}
	}
	marshal := func() string {
		t.Helper()
		raw, err := json.Marshal(records)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	records[31].Status = "running"
	records[31].Input = strings.Repeat("x", maxStepRecordBytes-len(marshal()))
	raw := marshal()
	if len(raw) != maxStepRecordBytes {
		t.Fatalf("临界记录大小 %d", len(raw))
	}
	spaced := strings.NewReplacer(":", ": ", ",", ", ").Replace(raw)
	for _, data := range []string{raw, spaced} {
		got, err := ReadWorkflowStepRecords(data)
		if err != nil || len(got) != 32 || got[31].Input != records[31].Input || got[0].Usage == nil || got[0].Usage.TotalTokens != 13 {
			t.Fatalf("应完整读回临界步骤和用量 %v", err)
		}
	}
	records[31].Input += "x"
	for _, invalid := range []string{marshal(), raw + strings.Repeat(" ", 2049), spaced[:len(spaced)-1]} {
		if _, err := ReadWorkflowStepRecords(invalid); err == nil {
			t.Fatal("超限或损坏记录应拒绝")
		}
	}
}
