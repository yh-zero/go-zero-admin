package aiservicelogic

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/pkg/agenttools"
)

func TestAIWorkspaceIntegrationRecoveryWithoutDetailOrReplay(t *testing.T) {
	h := newWorkspaceHarness(t)
	tool := &blockingWorkflowTool{name: fmt.Sprintf("recovery_%d", h.actor.UserId), started: make(chan struct{}), release: make(chan struct{})}
	close(tool.release)
	agenttools.RegisterIfAbsent(tool)
	workflow := h.create(fmt.Sprintf(`{"steps":[{"name":"不得重放","tool":"%s","input":{}}]}`, tool.name))
	tasks := h.service.AiTaskModel
	create := func() int64 {
		t.Helper()
		row, err := h.service.AiWorkflowModel.CreateTaskOwned(h.ctx, workflow, h.actor.UserId, "{}")
		if err != nil {
			t.Fatal(err)
		}
		return row.Id
	}
	stale := create()
	records := []model.WorkflowStepRecord{{Index: 0, Id: "one", Tool: tool.name, Status: "running", Usage: &model.WorkflowStepUsage{TotalTokens: 13}}}
	if err := tasks.AdvanceRecorded(h.ctx, stale, h.actor.UserId, 0, 0, "running", "", "", records); err != nil {
		t.Fatal(err)
	}
	boundary := create()
	large := []model.WorkflowStepRecord{
		{Index: 0, Status: "succeeded", Input: strings.Repeat("a", 63000), Output: strings.Repeat("b", 59000), Usage: &model.WorkflowStepUsage{TotalTokens: 37, Complete: true}},
		{Index: 1, Status: "running", Tool: tool.name},
	}
	raw, err := json.Marshal(large)
	if err != nil {
		t.Fatal(err)
	}
	large[1].Input = strings.Repeat("c", (128<<10)-len(raw))
	if err := tasks.AdvanceRecorded(h.ctx, boundary, h.actor.UserId, 0, 1, "running", large[0].Output, "", large); err != nil {
		t.Fatal(err)
	}
	for range 19 {
		create()
	}
	pending := create()
	if err := tasks.AdvanceRecorded(h.ctx, pending, h.actor.UserId, 0, 0, "pending_approval", "", "", nil); err != nil {
		t.Fatal(err)
	}
	cancelled := create()
	if err := tasks.CancelOwned(h.ctx, cancelled, h.actor.UserId); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.DB.ExecCtx(h.ctx, "UPDATE ai_task SET updated_at=DATE_SUB(NOW(),INTERVAL 101 SECOND) WHERE created_by=?", h.actor.UserId); err != nil {
		t.Fatal(err)
	}
	fresh := create()
	stop := h.service.StartWorkflowRecovery(h.ctx)
	defer stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		list, err := NewListAgentTasksLogic(h.ctx, h.service).ListAgentTasks(&aipb.ListAgentTasksRequest{Actor: h.actor, Page: &aipb.PageRequest{Page: 1, PageSize: 100}})
		if err != nil {
			t.Fatal(err)
		}
		failed := 0
		for _, row := range list.List {
			switch row.Id {
			case fresh:
				if row.Status != "running" {
					t.Fatal("新任务被提前终结")
				}
			case pending:
				if row.Status != "pending_approval" {
					t.Fatal("待审批被终结")
				}
			case cancelled:
				if row.Status != "cancelled" {
					t.Fatal("已取消任务被覆盖")
				}
			default:
				if row.Status == "failed" && strings.Contains(row.Error, "未知") {
					failed++
				}
			}
		}
		if failed == 21 && len(list.List) == 24 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("仅查询列表时收尾 %d 条，期望跨批次 21 条", failed)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tasks.AdvanceRecorded(h.ctx, stale, h.actor.UserId, 0, 1, "succeeded", "late", "", records); !errors.Is(err, model.ErrTaskState) {
		t.Fatalf("迟到结果被接受 %v", err)
	}
	row, err := tasks.FindOwned(h.ctx, stale, h.actor.UserId)
	if err != nil {
		t.Fatal(err)
	}
	steps, err := model.ReadWorkflowStepRecords(row.StepRecords)
	if err != nil || len(steps) != 1 || steps[0].Status != "failed" || steps[0].CompletedAt == 0 || steps[0].Usage == nil || steps[0].Usage.TotalTokens != 13 || tool.calls.Load() != 0 {
		t.Fatal("中断收尾须完整保留用量、禁止重放")
	}
	detail := h.task(boundary)
	if detail.Status != "failed" || !strings.Contains(detail.Error, "未知") || detail.CompletedAt == 0 || len(detail.Steps) != 2 ||
		detail.Steps[0].Usage == nil || detail.Steps[0].Usage.TotalTokens != 37 || !detail.Steps[0].Usage.Complete ||
		detail.Steps[0].Output != large[0].Output || detail.Steps[1].Status != "failed" || detail.Steps[1].Input != large[1].Input {
		t.Fatal("128 KiB 临界记录收尾后应保留步骤、已知用量和任务错误")
	}
}
