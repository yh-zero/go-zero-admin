package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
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

// Probe 仅用一次只读请求核对凭据和响应结构，不读取表单、不探测协议版本。
func (c *Client) Probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if c.cfg.Platform == "dify" {
		_, err := c.difyResource(ctx)
		return err
	}
	_, err := c.discoverRagFlow(ctx, "retrieval", 1, 1)
	return err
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
	out, err := c.discoverRagFlow(ctx, kind, page, size)
	if err == nil && out.Protocol == "auto" {
		out.Protocol = c.detectRagFlow(ctx)
		err = ctx.Err()
	}
	return out, err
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

func (c *Client) difyResource(ctx context.Context) (Resource, error) {
	var info difyInfo
	if err := c.json(ctx, "/info", nil, &info); err != nil {
		return Resource{}, err
	}
	resource := Resource{Name: strings.TrimSpace(info.Name), Kind: info.kind()}
	if info.Mode == "" || resource.Name == "" {
		return Resource{}, errProtocol
	}
	if resource.Kind == "" {
		return Resource{}, ErrUnsupported
	}
	return resource, nil
}

func (c *Client) discoverDify(ctx context.Context) (Discovery, error) {
	resource, err := c.difyResource(ctx)
	if err != nil {
		return Discovery{}, err
	}
	var params struct {
		Form []map[string]json.RawMessage `json:"user_input_form"`
	}
	if err := c.json(ctx, "/parameters", nil, &params); err != nil {
		return Discovery{}, err
	}
	if params.Form == nil {
		return Discovery{}, errProtocol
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
	if err != nil {
		return Discovery{}, err
	}
	if int64(len(items)) > size {
		return Discovery{}, errProtocol
	}
	out := Discovery{Protocol: c.protocol, List: make([]Resource, 0, len(items))}
	for _, item := range items {
		if !validId.MatchString(item.Id) {
			return Discovery{}, errProtocol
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
	return out, ctx.Err()
}

var ragVersion = regexp.MustCompile(`^[vV]?([01])\.[0-9]+\.[0-9]+(?:[-+][a-zA-Z0-9.+-]+)?$`)

// 只认上游明示的版本。列表格式不能可靠区分协议，也不向 API 前缀以外的地址发送密钥。
func (c *Client) detectRagFlow(ctx context.Context) string {
	// 版本探测是可选步骤，超时后保留已获取的资源供手动选择协议。
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	protocol, err := c.ragFlowProtocol(ctx)
	if err != nil {
		return "auto"
	}
	return protocol
}

func (c *Client) ragFlowProtocol(ctx context.Context) (string, error) {
	var response ragResponse
	if err := c.json(ctx, "/system/version", nil, &response); err != nil {
		return "", err
	}
	var info struct{ Version string }
	if err := response.decode(&info); err != nil && response.decode(&info.Version) != nil {
		return "", err
	}
	match := ragVersion.FindStringSubmatch(strings.TrimSpace(info.Version))
	if match == nil {
		return "", errProtocol
	}
	if match[1] == "0" {
		return "legacy", nil
	}
	return "v1", nil
}

// Diagnose 只读检查已绑定应用。多个元数据请求共用预算，不修改表单或切换协议。
func (c *Client) Diagnose(ctx context.Context, app App, fields []Field) (schema string, err error) {
	if !app.Valid(c.cfg.Platform) {
		return "none", ErrConfig
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if c.cfg.Platform == "ragflow" {
		if err := c.testRagFlow(ctx, app); err != nil {
			return "none", err
		}
		protocol, err := c.ragFlowProtocol(ctx)
		if err != nil {
			return "none", err
		}
		if protocol != c.protocol {
			return "none", errProtocol
		}
		return "none", nil
	}
	info, err := c.discoverDify(ctx)
	if errors.Is(err, ErrUnsupported) {
		return "unsupported", err
	}
	if err != nil {
		return "none", err
	}
	resource := info.List[0]
	if resource.Kind != app.Kind {
		return "changed", errSchema
	}
	if fields == nil {
		return "unsynced", nil
	}
	if !slices.EqualFunc(fields, resource.Fields, func(a, b Field) bool {
		return a.Name == b.Name && a.Label == b.Label && a.Type == b.Type && a.Required == b.Required &&
			a.MaxLength == b.MaxLength && a.Default == b.Default && slices.Equal(a.Options, b.Options)
	}) {
		return "changed", nil
	}
	return "current", nil
}
