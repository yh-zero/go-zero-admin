package upstream

import (
	"context"
	"encoding/json"
	"strings"
)

// RAGFlow 即使 HTTP 成功也可能携带业务错误，缺失 code 不能算成功。
type ragResponse struct {
	Code  *int
	Total *int64
	Data  json.RawMessage
}

func (r ragResponse) decode(dest any) error {
	if r.Code == nil {
		return errProtocol
	}
	if *r.Code != 0 {
		return statusError(*r.Code)
	}
	if string(r.Data) == "null" || (dest != nil && json.Unmarshal(r.Data, dest) != nil) {
		return errProtocol
	}
	return nil
}

type ragResource struct{ Id, Name string }

func (r ragResponse) resources(kind string) ([]ragResource, *int64, error) {
	var items []ragResource
	total := r.Total
	// 新版助手列表使用 data.chats；旧版及数据集列表使用 data 数组。
	if kind == "chat" && len(r.Data) > 0 && r.Data[0] == '{' {
		var list struct {
			Chats []ragResource
			Total *int64
		}
		if err := r.decode(&list); err != nil {
			return nil, nil, err
		}
		if list.Total != nil {
			total = list.Total
		}
		items = list.Chats
	} else if err := r.decode(&items); err != nil {
		return nil, nil, err
	}
	if items == nil || (total != nil && *total < 0) {
		return nil, nil, errProtocol
	}
	return items, total, nil
}

func (c *Client) testRagFlow(ctx context.Context, app App) error {
	resource := "/chats"
	if app.Kind == "retrieval" {
		resource = "/datasets"
	}
	var response ragResponse
	if err := c.json(ctx, resource+"?page_size=1&id="+app.ExternalId, nil, &response); err != nil {
		return err
	}
	items, _, err := response.resources(app.Kind)
	if err != nil {
		return err
	}
	if len(items) != 1 || items[0].Id != app.ExternalId {
		return errNotFound
	}
	return nil
}

type ragChunk struct {
	DocumentName    string `json:"document_name"`
	DocumentKeyword string `json:"document_keyword"`
	Content         string
}

func (chunk ragChunk) title() string {
	if strings.TrimSpace(chunk.DocumentName) == "" {
		return chunk.DocumentKeyword
	}
	return chunk.DocumentName
}

// 对话中的 [n] 对应本帧快照的第 n 项。重复和空片段也占序号，截断只移除尾部。
// 未给出 reference 时沿用最近快照，显式空值则撤回先前的来源。
func (r *Result) replaceRagSources(raw json.RawMessage) error {
	if raw == nil {
		return nil
	}
	var ref struct{ Chunks []ragChunk }
	if json.Unmarshal(raw, &ref) != nil {
		return errProtocol
	}
	r.Sources = nil
	for _, chunk := range ref.Chunks[:min(len(ref.Chunks), maxSources)] {
		r.Sources = append(r.Sources, clippedSource(chunk.title(), chunk.Content))
	}
	return nil
}

func (c *Client) retrieve(ctx context.Context, app App, query string, result *Result, emit func(string) error) error {
	payload := map[string]any{"question": query, "dataset_ids": []string{app.ExternalId}, "page_size": 5}
	var response ragResponse
	if err := c.json(ctx, "/retrieval", payload, &response); err != nil {
		return err
	}
	var data struct{ Chunks []ragChunk }
	if err := response.decode(&data); err != nil {
		return err
	}
	if data.Chunks == nil {
		return errProtocol
	}
	for _, chunk := range data.Chunks {
		result.source(chunk.title(), chunk.Content)
	}
	if len(result.Sources) == 0 {
		return emit("未检索到相关资料。")
	}
	var parts []string
	for _, src := range result.Sources {
		parts = append(parts, src.Title+"\n"+src.Content)
	}
	return emit(strings.Join(parts, "\n\n"))
}

func (c *Client) ragChat(ctx context.Context, app App, in Input, result *Result, answer *answerBuffer) error {
	path := "/chat/completions"
	payload := map[string]any{"question": in.Query, "stream": true}
	if c.cfg.Legacy {
		// 0.x 未传会话时上游仅返回开场白，先创建会话，避免丢失首个问题。
		base := "/chats/" + app.ExternalId
		if result.SessionId == "" {
			var response ragResponse
			if err := c.json(ctx, base+"/sessions", map[string]string{"user_id": in.User}, &response); err != nil {
				return err
			}
			var session struct{ Id string }
			if err := response.decode(&session); err != nil {
				return err
			}
			if session.Id == "" || result.session(session.Id) != nil {
				return errProtocol
			}
		}
		path = base + "/completions"
	} else {
		payload["chat_id"] = app.ExternalId
	}
	if result.SessionId != "" {
		payload["session_id"] = result.SessionId
	}

	var thinking bool
	return c.stream(ctx, path, payload, func(data []byte) (bool, error) {
		var response ragResponse
		if json.Unmarshal(data, &response) != nil {
			return false, errProtocol
		}
		if string(response.Data) == "true" {
			return !thinking, response.decode(nil)
		}
		var chunk struct {
			Answer    string
			SessionId string `json:"session_id"`
			ChatId    string `json:"chat_id"`
			Final     *bool
			Start     bool `json:"start_to_think"`
			End       bool `json:"end_to_think"`
			Reference json.RawMessage
			Usage     struct {
				TotalTokens *int64 `json:"total_tokens"`
			}
		}
		if err := response.decode(&chunk); err != nil {
			return false, err
		}
		if (chunk.ChatId != "" && chunk.ChatId != app.ExternalId) ||
			result.session(chunk.SessionId) != nil {
			return false, errProtocol
		}
		result.usage(chunk.Usage.TotalTokens)
		if err := result.replaceRagSources(chunk.Reference); err != nil {
			return false, err
		}
		// 1.1 的模型异常也可能封装在 code=0 的普通回答帧中，后面还会跟成功结束帧。
		if strings.Contains(chunk.Answer, "**ERROR**") {
			return false, ErrUpstream
		}
		if chunk.Start {
			thinking = true
			return false, nil
		}
		if chunk.End {
			// 思考结束标记与首段正文可能在同一帧。
			thinking = false
			chunk.Answer = strings.TrimPrefix(chunk.Answer, "</think>")
		}
		if thinking || chunk.Answer == "" {
			return false, nil
		}
		// 0.23 发送累计文本。0.24 和 1.x 仅在非空 final 帧提供完整终稿。
		if (c.cfg.Legacy && chunk.Final == nil) || (chunk.Final != nil && *chunk.Final) {
			if strings.HasPrefix(chunk.Answer, "<think>") {
				_, after, closed := strings.Cut(chunk.Answer, "</think>")
				if !closed {
					return false, nil
				}
				chunk.Answer = after
			}
			return false, answer.replace(chunk.Answer)
		}
		return false, answer.append(chunk.Answer)
	})
}
