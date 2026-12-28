package upstream

import (
	"context"
	"encoding/json"
	"strings"
)

type difyEvent struct {
	Event          string
	Status         json.RawMessage
	Answer         string
	ConversationId string `json:"conversation_id"`
	Metadata       struct {
		Usage struct {
			TotalTokens *int64 `json:"total_tokens"`
		}
		Resources []struct {
			DocumentName string `json:"document_name"`
			Content      string
		} `json:"retriever_resources"`
	}
	Data json.RawMessage
}

func (c *Client) dify(ctx context.Context, app App, in Input, inputs map[string]any, result *Result, answer *answerBuffer) error {
	payload := map[string]any{"inputs": inputs, "user": in.User, "response_mode": "streaming"}
	path := "/chat-messages"
	if app.Kind == "workflow" {
		path = "/workflows/run"
	} else {
		payload["query"] = in.Query
		payload["conversation_id"] = in.SessionId
	}

	// Chatflow 可能先结束消息再结束工作流，也可能直接命中标注而不启动工作流。
	var running, messageEnd, agent bool
	return c.stream(ctx, path, payload, func(data []byte) (bool, error) {
		var e difyEvent
		if json.Unmarshal(data, &e) != nil || e.Event == "" || result.session(e.ConversationId) != nil {
			return false, errProtocol
		}
		switch e.Event {
		case "message", "agent_message", "message_replace":
			if app.Kind != "chat" || messageEnd {
				break
			}
			// Agent 收尾的 message 与内容审核的 message_replace 都是整条回答。
			if e.Event == "message_replace" || (agent && e.Event == "message" && e.Answer != "") {
				return false, answer.replace(e.Answer)
			}
			agent = agent || e.Event == "agent_message"
			return false, answer.append(e.Answer)
		case "message_end":
			if app.Kind != "chat" {
				break
			}
			result.usage(e.Metadata.Usage.TotalTokens)
			for _, src := range e.Metadata.Resources {
				result.source(src.DocumentName, src.Content)
			}
			messageEnd = true
			return !running, nil
		case "workflow_started":
			running = true
		case "workflow_finished":
			var run struct {
				Status      string
				Outputs     json.RawMessage
				TotalTokens *int64 `json:"total_tokens"`
			}
			if json.Unmarshal(e.Data, &run) != nil {
				return false, errProtocol
			}
			result.usage(run.TotalTokens)
			if run.Status != "succeeded" {
				return false, ErrUpstream
			}
			if app.Kind == "workflow" {
				return true, answer.append(workflowOutput(run.Outputs))
			}
			running = false
			return messageEnd, nil
		case "error":
			var status int
			if json.Unmarshal(e.Status, &status) != nil {
				return false, ErrUpstream
			}
			return false, statusError(status)
		case "workflow_paused":
			return false, ErrUpstream
		}
		return false, nil
	})
}

func workflowOutput(data json.RawMessage) string {
	var outputs map[string]json.RawMessage
	if json.Unmarshal(data, &outputs) != nil {
		return ""
	}
	for _, field := range []string{"text", "result", "answer"} {
		var value string
		if json.Unmarshal(outputs[field], &value) == nil && strings.TrimSpace(value) != "" {
			return value
		}
	}
	// 自定义输出全为 null 或空白时没有正文。数字、布尔值及结构化结果保留原始 JSON。
	for _, raw := range outputs {
		var value string
		if json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) != "" {
			return string(data)
		}
	}
	return ""
}
