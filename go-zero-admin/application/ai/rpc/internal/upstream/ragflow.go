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

// 1.1 可能在 code=0 的回答帧中返回模型异常，之后仍发送成功终帧。
// 错误以帧首或行首的 **ERROR**: 标识。只暂存可能跨帧的前缀，正文中的加粗文字照常输出。
func splitRagDelta(pending, text string) (safe, next string, err error) {
	const marker = "**ERROR**:"
	joined := pending + text
	// 连续的星号可能让下一帧从上一个前缀中间开始匹配。
	for i := range len(pending) {
		if strings.HasPrefix(joined[i:], marker) {
			return "", "", ErrUpstream
		}
		if strings.HasPrefix(marker, joined[i:]) {
			return joined[:i], joined[i:], nil
		}
	}
	var last string
	for line := range strings.SplitSeq(text, "\n") {
		last = strings.TrimLeft(line, " \t\r")
		if strings.HasPrefix(last, marker) {
			return "", "", ErrUpstream
		}
	}
	if last != "" && strings.HasPrefix(marker, last) {
		return joined[:len(joined)-len(last)], marker[:len(last)], nil
	}
	return joined, "", nil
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
	var pending, hidden string
	return c.stream(ctx, path, payload, func(data []byte) (bool, error) {
		var response ragResponse
		if json.Unmarshal(data, &response) != nil {
			return false, errProtocol
		}
		if string(response.Data) == "true" {
			if err := response.decode(nil); err != nil {
				return false, err
			}
			if thinking {
				return false, ErrIncomplete
			}
			return true, answer.append(pending)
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
		if chunk.Start {
			thinking = true
			chunk.Answer = strings.TrimPrefix(chunk.Answer, "<think>")
		} else if chunk.End {
			// 思考结束标记与首段正文可能在同一帧。
			thinking = false
			hidden = ""
			chunk.Answer = strings.TrimPrefix(chunk.Answer, "</think>")
		}
		if chunk.Answer == "" {
			return false, nil
		}
		if thinking {
			_, next, err := splitRagDelta(hidden, chunk.Answer)
			hidden = next
			return false, err
		}
		// 0.23 发送累计文本。0.24 和 1.x 仅在非空 final 帧提供完整终稿。
		snapshot := (c.cfg.Legacy && chunk.Final == nil) || (chunk.Final != nil && *chunk.Final)
		if snapshot {
			if rest, ok := strings.CutPrefix(chunk.Answer, "<think>"); ok {
				// 思考未闭合时正文为空，也要撤回旧预览，等待后续累计帧补齐。
				reasoning, after, _ := strings.Cut(rest, "</think>")
				if _, _, err := splitRagDelta("", reasoning); err != nil {
					return false, err
				}
				chunk.Answer = after
			}
			pending = ""
		}
		safe, next, err := splitRagDelta(pending, chunk.Answer)
		if err != nil {
			return false, err
		}
		pending = next
		if snapshot {
			return false, answer.replace(safe)
		}
		return false, answer.append(safe)
	})
}
