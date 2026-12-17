package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Discovery struct {
	Protocol string     `json:"protocol"`
	List     []Resource `json:"list"`
	HasMore  bool       `json:"has_more"`
}

type Resource struct {
	Id     string  `json:"id"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Fields []Field `json:"fields"`
}

// Discover 仅获取资源元信息。Dify 的应用密钥唯一对应一个应用，不需要列举工作区。
func (c *Client) Discover(ctx context.Context, kind string, page, size int64) (Discovery, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if c.cfg.Platform == "dify" {
		if kind != "" {
			return Discovery{}, ErrConfig
		}
		return c.discoverDify(ctx)
	}
	if (kind != "chat" && kind != "retrieval") || page < 1 || page > 1000000 || size < 1 || size > 100 {
		return Discovery{}, ErrConfig
	}
	return c.discoverRagFlow(ctx, kind, page, size)
}

type difyInfo struct{ Name, Mode string }

func (info difyInfo) kind() string {
	switch info.Mode {
	case "workflow":
		return "workflow"
	case "chat", "advanced-chat", "agent-chat", "agent":
		return "chat"
	}
	return ""
}

func (c *Client) discoverDify(ctx context.Context) (Discovery, error) {
	var info difyInfo
	if err := c.json(ctx, "/info", nil, &info); err != nil {
		return Discovery{}, err
	}
	resource := Resource{Name: strings.TrimSpace(info.Name), Kind: info.kind()}
	if info.Mode == "" || resource.Name == "" {
		return Discovery{}, ErrUpstream
	}
	if resource.Kind == "" {
		return Discovery{}, ErrUnsupported
	}
	var params struct {
		Form []map[string]json.RawMessage `json:"user_input_form"`
	}
	if err := c.json(ctx, "/parameters", nil, &params); err != nil {
		return Discovery{}, err
	}
	if params.Form == nil {
		return Discovery{}, ErrUpstream
	}
	fields, err := parseFields(params.Form)
	if err != nil {
		return Discovery{}, err
	}
	resource.Fields = fields
	return Discovery{Protocol: "dify", List: []Resource{resource}}, nil
}

func (c *Client) discoverRagFlow(ctx context.Context, kind string, page, size int64) (Discovery, error) {
	path := "/chats"
	if kind == "retrieval" {
		path = "/datasets"
	}
	var response ragResponse
	if err := c.json(ctx, fmt.Sprintf("%s?page=%d&page_size=%d", path, page, size), nil, &response); err != nil {
		return Discovery{}, err
	}
	items, total, err := response.resources(kind)
	if err != nil || int64(len(items)) > size {
		return Discovery{}, ErrUpstream
	}
	out := Discovery{Protocol: c.protocol, List: make([]Resource, 0, len(items))}
	for _, item := range items {
		if !validId.MatchString(item.Id) {
			return Discovery{}, ErrUpstream
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = item.Id
		}
		out.List = append(out.List, Resource{Id: item.Id, Name: name, Kind: kind, Fields: []Field{}})
	}
	// 旧版助手列表没有 total，恰好满页时继续提供下一页入口。
	out.HasMore = int64(len(items)) == size
	if total != nil {
		out.HasMore = *total > page*size
	}
	if out.Protocol == "auto" {
		out.Protocol = c.detectRagFlow(ctx)
	}
	return out, ctx.Err()
}

var ragVersion = regexp.MustCompile(`^[vV]?([01])\.[0-9]+\.[0-9]+(?:[-+][a-zA-Z0-9.+-]+)?$`)

// 只认上游明示的版本。列表格式不能可靠区分协议，也不向 API 前缀以外的地址发送密钥。
func (c *Client) detectRagFlow(ctx context.Context) string {
	// 版本探测是可选步骤，超时后保留已获取的资源供手动选择协议。
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var response ragResponse
	if c.json(ctx, "/system/version", nil, &response) != nil {
		return "auto"
	}
	var info struct{ Version string }
	if response.decode(&info) != nil && response.decode(&info.Version) != nil {
		return "auto"
	}
	match := ragVersion.FindStringSubmatch(strings.TrimSpace(info.Version))
	if match == nil {
		return "auto"
	}
	if match[1] == "0" {
		return "legacy"
	}
	return "v1"
}
