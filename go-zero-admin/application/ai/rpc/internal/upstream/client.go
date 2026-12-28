// Package upstream 对接服务端预设或经公网校验的 AI 应用地址。
package upstream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	ErrConfig      = errors.New("AI 连接或应用配置无效")
	ErrInputs      = errors.New("应用参数不符合表单要求")
	ErrUnsupported = errors.New("暂不支持该应用类型或输入表单")
	ErrUpstream    = errors.New("AI 上游请求失败")
	ErrIncomplete  = errors.New("AI 上游响应不完整")

	validId = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

const (
	maxFrame   = 1 << 20
	maxAnswer  = 256 << 10
	maxSources = 10
)

type Config struct {
	Platform, BaseURL, APIKey string
	Legacy                    bool
}

type App struct{ Kind, ExternalId string }

func (a App) Valid(platform string) bool {
	switch platform {
	case "dify":
		return (a.Kind == "chat" || a.Kind == "workflow") && a.ExternalId == ""
	case "ragflow":
		return (a.Kind == "chat" || a.Kind == "retrieval") && validId.MatchString(a.ExternalId)
	}
	return false
}

type Input struct {
	User, Query, SessionId string
	Fields                 []Field
	Inputs                 map[string]string
}

type Source struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

type Result struct {
	SessionId string
	// 上游终稿可能修订已推送的文字或引用，只有调用成功时才交付完整答案。
	Answer  string
	Tokens  *int64
	Sources []Source
}

type answerBuffer struct {
	text strings.Builder
	emit func(string) error
}

func (b *answerBuffer) append(delta string) error {
	if b.text.Len()+len(delta) > maxAnswer {
		return ErrUpstream
	}
	b.text.WriteString(delta)
	if delta != "" && b.emit != nil {
		return b.emit(delta)
	}
	return nil
}

func (b *answerBuffer) replace(answer string) error {
	if delta, ok := strings.CutPrefix(answer, b.text.String()); ok {
		return b.append(delta)
	}
	// SSE 的 delta 只能追加。改写已发送的内容后，等 done 统一展示终稿。
	b.emit = nil
	b.text.Reset()
	return b.append(answer)
}

func (r *Result) usage(tokens *int64) {
	// 浏览器无法准确表示的计数按未知处理，避免展示错误用量。
	if tokens != nil && *tokens >= 0 && *tokens < 1<<53 {
		r.Tokens = tokens
	}
}

func (r *Result) session(id string) error {
	if id != "" {
		if !validId.MatchString(id) || (r.SessionId != "" && r.SessionId != id) {
			return ErrUpstream
		}
		r.SessionId = id
	}
	return nil
}

func clippedSource(title, content string) Source {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "参考资料"
	}
	return Source{clip(title, 200), clip(strings.TrimSpace(content), 1000)}
}

func (r *Result) source(title, content string) {
	if len(r.Sources) >= maxSources || (strings.TrimSpace(title) == "" && strings.TrimSpace(content) == "") {
		return
	}
	src := clippedSource(title, content)
	if !slices.Contains(r.Sources, src) {
		r.Sources = append(r.Sources, src)
	}
}

func clip(s string, limit int) string {
	for i := range s {
		if limit == 0 {
			return s[:i] + "…"
		}
		limit--
	}
	return s
}

type Client struct {
	cfg        Config
	protocol   string
	httpClient *http.Client
}

func New(cfg Config) (*Client, error) {
	protocol := "v1"
	if cfg.Platform == "dify" {
		protocol = "dify"
	} else if cfg.Legacy {
		protocol = "legacy"
	}
	return NewDynamic(cfg, protocol)
}

// NewDynamic 接收已通过服务端地址白名单校验的配置。auto 只能探测，生成前必须明确协议。
func NewDynamic(cfg Config, protocol string) (*Client, error) {
	return newClient(cfg, protocol, transport)
}

func newClient(cfg Config, protocol string, httpClient *http.Client) (*Client, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(cfg.BaseURL, "#") ||
		cfg.APIKey == "" || strings.ContainsAny(cfg.APIKey, " \t\r\n") {
		return nil, ErrConfig
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	switch cfg.Platform {
	case "dify":
		if cfg.Legacy || protocol != "dify" {
			return nil, ErrConfig
		}
		if strings.Trim(u.Path, "/") == "" {
			cfg.BaseURL += "/v1"
		}
	case "ragflow":
		if protocol != "auto" && protocol != "legacy" && protocol != "v1" {
			return nil, ErrConfig
		}
		cfg.Legacy = protocol == "legacy"
		if strings.Trim(u.Path, "/") == "" {
			cfg.BaseURL += "/api/v1"
		}
	default:
		return nil, ErrConfig
	}
	return &Client{cfg: cfg, protocol: protocol, httpClient: httpClient}, nil
}

// Test 只读应用或数据集元信息，不启动工作流、不调用模型。
func (c *Client) Test(ctx context.Context, app App) error {
	if !app.Valid(c.cfg.Platform) {
		return ErrConfig
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if c.cfg.Platform == "ragflow" {
		return c.testRagFlow(ctx, app)
	}
	var info difyInfo
	if err := c.json(ctx, "/info", nil, &info); err != nil {
		return err
	}
	if info.kind() != app.Kind {
		return ErrUpstream
	}
	return nil
}

// Run 仅执行一次。即使下游取消或流中断，也交回已经确认的会话与用量。
func (c *Client) Run(ctx context.Context, app App, in Input, emit func(string) error) (Result, error) {
	var result Result
	if c.protocol == "auto" || !app.Valid(c.cfg.Platform) || emit == nil || strings.TrimSpace(in.User) == "" ||
		strings.TrimSpace(in.Query) == "" || result.session(in.SessionId) != nil {
		return result, ErrConfig
	}
	inputs, err := buildInputs(app, in, false)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	answer := &answerBuffer{emit: func(delta string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return emit(delta)
	}}
	switch {
	case c.cfg.Platform == "dify":
		err = c.dify(ctx, app, in, inputs, &result, answer)
	case app.Kind == "retrieval":
		err = c.retrieve(ctx, app, in.Query, &result, answer.append)
	default:
		err = c.ragChat(ctx, app, in, &result, answer)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, ctxErr
	}
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(answer.text.String()) == "" || (app.Kind == "chat" && result.SessionId == "") {
		return result, ErrIncomplete
	}
	result.Answer = answer.text.String()
	return result, nil
}

var transport = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c *Client) request(ctx context.Context, path string, payload any) (io.ReadCloser, error) {
	method := http.MethodGet
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, ErrConfig
		}
		method, body = http.MethodPost, bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, body)
	if err != nil {
		return nil, ErrConfig
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, ErrConfig) {
			return nil, ErrConfig
		}
		// 上游可能已收到 POST。无法确认执行结果，不能认定失败后再重发。
		if method == http.MethodPost {
			return nil, ErrIncomplete
		}
		// net/http 的错误包含地址，不透传至日志或调用方。
		return nil, errConnection
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, statusError(resp.StatusCode)
	}
	return resp.Body, nil
}

func (c *Client) json(ctx context.Context, path string, payload, dest any) error {
	body, err := c.request(ctx, path, payload)
	if err != nil {
		return err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxFrame+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && payload != nil {
		return ErrIncomplete
	}
	if err != nil || len(data) > maxFrame {
		return ErrUpstream
	}
	if json.Unmarshal(data, dest) != nil {
		return errProtocol
	}
	return nil
}

// 仅收到完整的业务终帧才算成功。兼容注释心跳、CRLF 和同一帧内的多行 data。
func (c *Client) stream(ctx context.Context, path string, payload any, event func([]byte) (bool, error)) error {
	body, err := c.request(ctx, path, payload)
	if err != nil {
		return err
	}
	defer body.Close()
	scanner := bufio.NewScanner(io.LimitReader(body, 32<<20))
	scanner.Buffer(make([]byte, 4096), maxFrame)
	var frame []byte
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := scanner.Bytes()
		if len(line) == 0 {
			if len(frame) == 0 {
				continue
			}
			done, err := event(frame)
			if err != nil || done {
				return err
			}
			frame = frame[:0]
		} else if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if len(frame)+len(data)+1 > maxFrame {
				return ErrUpstream
			}
			frame = append(frame, data...)
			frame = append(frame, '\n')
		}
	}
	return ErrIncomplete
}
