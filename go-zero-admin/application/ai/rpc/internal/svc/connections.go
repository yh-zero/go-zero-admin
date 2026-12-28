package svc

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/upstream"
)

func (s *ServiceContext) configureKeys(c config.Config) {
	s.InstanceId = strings.TrimSpace(c.InstanceId)
	if utf8.RuneCountInString(s.InstanceId) > 64 || strings.ContainsRune(s.InstanceId, 0) {
		panic("AI 实例标识无效")
	}
	for item := range strings.SplitSeq(c.AllowedBases, ",") {
		base := strings.TrimRight(strings.TrimSpace(item), "/")
		if base == "" {
			continue
		}
		u, err := url.Parse(base)
		if err != nil || len(base) > 512 || u.Hostname() == "" || u.User != nil ||
			(u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(base, "?#%\\") ||
			(u.Path != "" && path.Clean(u.Path) != u.Path) {
			panic("AI 地址白名单无效")
		}
		if !slices.Contains(s.AllowedBases, base) {
			s.AllowedBases = append(s.AllowedBases, base)
		}
	}
	if c.ConnectionKey == "" {
		return
	}
	key, err := base64.StdEncoding.DecodeString(c.ConnectionKey)
	if err != nil || len(key) != 32 {
		panic("AI 连接主密钥格式无效")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		panic("AI 连接主密钥无效")
	}
	s.keys, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic("AI 连接加密初始化失败")
	}
	s.clients = make(map[int64]Connection)
}

func (s *ServiceContext) Editable() bool {
	return s.keys != nil && s.InstanceId != ""
}

func (s *ServiceContext) Allowed(name, base string) bool {
	_, static := s.Connections[name]
	return !static && s.Editable() && (slices.Contains(s.AllowedBases, base) || upstream.PublicBase(base))
}

// 保存前检查解析结果。实际请求仍须在拨号时重新校验，不能依赖预检结果。
func (s *ServiceContext) ValidateBase(ctx context.Context, base string) error {
	if !s.Editable() {
		return upstream.ErrConfig
	}
	if slices.Contains(s.AllowedBases, base) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return upstream.CheckPublicBase(ctx, base)
}

// 测试、保存以及加载已有连接共用同一目标策略。只有运维预设地址可以访问内网。
func (s *ServiceContext) NewConnectionClient(c model.AiConnection, key string) (*upstream.Client, error) {
	if !s.Allowed(c.Name, c.BaseUrl) {
		return nil, upstream.ErrConfig
	}
	cfg := upstream.Config{Platform: c.Platform, BaseURL: c.BaseUrl, APIKey: key}
	if slices.Contains(s.AllowedBases, c.BaseUrl) {
		return upstream.NewDynamic(cfg, c.Protocol)
	}
	return upstream.NewPublic(cfg, c.Protocol)
}

// 认证数据绑定部署、连接与目标，复制到其他记录的密文不能解密。
func (s *ServiceContext) binding(c model.AiConnection) []byte {
	return []byte(strings.Join([]string{s.InstanceId, c.Name, c.Platform, c.BaseUrl, c.Protocol}, "\x00"))
}

func (s *ServiceContext) Seal(c model.AiConnection, key string) (string, error) {
	if _, err := s.NewConnectionClient(c, key); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(s.keys.Seal(nil, nil, []byte(key), s.binding(c))), nil
}

func (s *ServiceContext) Open(c model.AiConnection) (string, error) {
	if !s.Allowed(c.Name, c.BaseUrl) {
		return "", upstream.ErrConfig
	}
	data, err := base64.StdEncoding.DecodeString(c.ApiKeyEncrypted)
	if err != nil || len(data) < s.keys.Overhead() {
		return "", upstream.ErrConfig
	}
	key, err := s.keys.Open(nil, nil, data, s.binding(c))
	if err != nil {
		return "", upstream.ErrConfig
	}
	return string(key), nil
}

// 版本由每次授权查询读取，缓存只复用已校验的客户端，不缓存启停状态及权限。
func (s *ServiceContext) Client(c model.AiConnection) (Connection, error) {
	if c.Enabled != 1 || !s.Allowed(c.Name, c.BaseUrl) {
		return Connection{}, upstream.ErrConfig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.clients[c.Id]; ok && v.Version == c.Version {
		return v, nil
	}
	key, err := s.Open(c)
	if err != nil {
		return Connection{}, err
	}
	client, err := s.NewConnectionClient(c, key)
	if err != nil {
		return Connection{}, err
	}
	v := Connection{Id: c.Id, Version: c.Version, Platform: c.Platform, BaseUrl: c.BaseUrl, Protocol: c.Protocol, Client: client}
	if len(s.clients) >= 256 {
		clear(s.clients)
	}
	s.clients[c.Id] = v
	return v, nil
}

func (s *ServiceContext) Forget(id int64) {
	s.mu.Lock()
	delete(s.clients, id)
	s.mu.Unlock()
}
