package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// WorkflowStepRecord 保留本次任务真正使用的输入；审批不重新读取可变的工作流。
type WorkflowStepRecord struct {
	Index       int64              `json:"index"`
	Id          string             `json:"id"`
	Name        string             `json:"name"`
	Tool        string             `json:"tool"`
	Input       string             `json:"input"`
	Status      string             `json:"status"`
	Output      string             `json:"output"`
	Error       string             `json:"error"`
	StartedAt   int64              `json:"started_at"`
	CompletedAt int64              `json:"completed_at"`
	Usage       *WorkflowStepUsage `json:"usage,omitempty"`
}

// WorkflowStepUsage 与步骤终态一起保存，缺失字段表示历史记录或尚未尝试模型调用。
type WorkflowStepUsage struct {
	Scope            string `json:"scope"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	Complete         bool   `json:"complete"`
}

const maxStepRecordBytes = 128 << 10

func ReadWorkflowStepRecords(raw string) ([]WorkflowStepRecord, error) {
	if raw == "" {
		return []WorkflowStepRecord{}, nil
	}
	// MySQL 输出 JSON 时会为冒号、逗号添加空格。32 步各含至多 16 个字段，
	// 给这些分隔符留出有界余量，实际记录仍按紧凑 JSON 的 128 KiB 上限校验。
	if len(raw) > maxStepRecordBytes+2048 {
		return nil, errors.New("invalid workflow step records")
	}
	data := []byte(raw)
	if len(data) > maxStepRecordBytes {
		var compact bytes.Buffer
		if json.Compact(&compact, data) != nil || compact.Len() > maxStepRecordBytes {
			return nil, errors.New("invalid workflow step records")
		}
		data = compact.Bytes()
	}
	var records []WorkflowStepRecord
	if json.Unmarshal(data, &records) != nil || len(records) > 32 {
		return nil, errors.New("invalid workflow step records")
	}
	for i, record := range records {
		if record.Index != int64(i) {
			return nil, errors.New("invalid workflow record index")
		}
	}
	return records, nil
}

func (m *customAiTaskModel) AdvanceRecorded(ctx context.Context, id, ownerId, expectedStep, nextStep int64, status, result, errorMessage string, records []WorkflowStepRecord) error {
	raw, err := json.Marshal(records)
	if err != nil || len(raw) > maxStepRecordBytes || len(result) > 60000 {
		return errors.New("workflow records exceed size limit")
	}
	completed := "NULL"
	if status == "succeeded" || status == "failed" {
		completed = "NOW()"
	}
	return m.changeState(ctx, id, "UPDATE ai_task SET status=?,next_step=?,result=?,error=?,step_records=?,completed_at="+completed+",updated_at=NOW() WHERE id=? AND created_by=? AND status='running' AND next_step=?", status, nextStep, result, errorMessage, string(raw), id, ownerId, expectedStep)
}

func (m *customAiTaskModel) CancelOwned(ctx context.Context, id, ownerId int64) error {
	changed := false
	err := m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		var row TaskRow
		if err := session.QueryRowCtx(ctx, &row, taskSelect+"WHERE id=? AND created_by=? FOR UPDATE", id, ownerId); err != nil {
			return err
		}
		if row.Status == "cancelled" {
			return nil
		}
		if row.Status != "running" && row.Status != "pending" && row.Status != "pending_approval" {
			return ErrTaskState
		}
		records, err := ReadWorkflowStepRecords(row.StepRecords)
		if err != nil {
			return err
		}
		if row.NextStep < int64(len(records)) {
			record := &records[row.NextStep]
			record.Status = "cancelled"
			record.CompletedAt = time.Now().UnixMilli()
			record.Error = "已请求取消，当前工具可能已产生外部作用，请核对结果"
		}
		raw, _ := json.Marshal(records)
		result, err := session.ExecCtx(ctx, "UPDATE ai_task SET status='cancelled',error=?,step_records=?,completed_at=NOW(),updated_at=NOW() WHERE id=? AND created_by=? AND status=? AND next_step=?", "用户取消；已发生的外部操作不会撤回", string(raw), id, ownerId, row.Status, row.NextStep)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrTaskState
		}
		changed = true
		return nil
	})
	if err != nil {
		return err
	}
	if changed {
		if err := m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminAiTaskIdPrefix, id)); err != nil {
			return ErrTaskCommitted
		}
	}
	return nil
}

// 超过执行上限的 running 只置未知失败；按当前断点局部更新，保留已有用量、快照及结果。
// 历史步骤结构不合法时仅收尾任务，不让单条坏记录阻塞后续任务。
const staleCondition = "status='running' AND updated_at < DATE_SUB(NOW(), INTERVAL 100 SECOND)"
const staleMessage = "任务执行中断或超时，结果可能未知，请核对后另行运行"

// 临界记录仅把 running 或 pending_approval 缩短为 failed。任务级错误和完成时间始终保留。
// 常规记录为错误、毫秒时间戳和历史缺失字段预留空间，避免超限导致详情无法读取。
const staleRecordBudget = maxStepRecordBytes - len(staleMessage) - 64

const failStaleSQL = `UPDATE ai_task SET status='failed',error=?,
    step_records=CASE WHEN JSON_TYPE(step_records)='ARRAY' AND JSON_LENGTH(step_records)>next_step
        AND JSON_UNQUOTE(JSON_EXTRACT(step_records,CONCAT('$[',next_step,'].status'))) IN ('running','pending_approval')
        THEN IF(OCTET_LENGTH(CAST(step_records AS CHAR CHARACTER SET utf8mb4)) > ?,
            JSON_SET(step_records,CONCAT('$[',next_step,'].status'),'failed'),
            JSON_SET(step_records,CONCAT('$[',next_step,'].status'),'failed',
                CONCAT('$[',next_step,'].error'),?,CONCAT('$[',next_step,'].completed_at'),?))
        ELSE step_records END,completed_at=NOW(),updated_at=NOW() WHERE ` + staleCondition

func (m *customAiTaskModel) FailStaleOwned(ctx context.Context, id, ownerId int64) error {
	err := m.changeState(ctx, id, failStaleSQL+" AND id=? AND created_by=?", staleMessage, staleRecordBudget, staleMessage, time.Now().UnixMilli(), id, ownerId)
	if errors.Is(err, ErrTaskState) {
		return nil
	}
	return err
}

// FailStaleBatch 仅扫描到期主键，写入时复核状态与时间，避免覆盖并发审批、取消或完成。
func (m *customAiTaskModel) FailStaleBatch(ctx context.Context) (bool, error) {
	const limit = 20
	var ids []int64
	if err := m.QueryRowsNoCacheCtx(ctx, &ids, "SELECT id FROM ai_task WHERE "+staleCondition+" ORDER BY updated_at,id LIMIT ?", limit); err != nil || len(ids) == 0 {
		return false, err
	}
	args := []any{staleMessage, staleRecordBudget, staleMessage, time.Now().UnixMilli()}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
		keys = append(keys, fmt.Sprintf("%s%d", cacheGozeroAdminAiTaskIdPrefix, id))
	}
	if _, err := m.conn.ExecCtx(ctx, failStaleSQL+" AND id IN (?"+strings.Repeat(",?", len(ids)-1)+")", args...); err != nil {
		return false, err
	}
	if err := m.DelCacheCtx(ctx, keys...); err != nil {
		return false, ErrTaskCommitted
	}
	return len(ids) == limit, nil
}
