package svc

import (
	"crypto/cipher"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/upstream"
)

type Connection struct {
	Platform          string
	Client            *upstream.Client
	Id, Version       int64
	BaseUrl, Protocol string
}

type ServiceContext struct {
	Store        *model.Store
	Connections  map[string]Connection
	InstanceId   string
	AllowedBases []string
	Limiter      *CallLimiter
	keys         cipher.AEAD
	mu           sync.Mutex
	clients      map[int64]Connection
}

func NewServiceContext(c config.Config) *ServiceContext {
	s := &ServiceContext{Store: model.NewStore(sqlx.NewMysql(c.Mysql.DataSource)), Connections: make(map[string]Connection)}
	s.configureKeys(c)
	s.Limiter = newCallLimiter(c.Limits, s.InstanceId)
	for _, entry := range c.Connections {
		if entry.BaseUrl == "" && entry.ApiKey == "" {
			continue
		}
		_, exists := s.Connections[entry.Name]
		client, err := upstream.New(upstream.Config{Platform: entry.Platform, BaseURL: entry.BaseUrl, APIKey: entry.ApiKey, Legacy: entry.Legacy})
		if err != nil || exists || entry.Name == "" || strings.TrimSpace(entry.Name) != entry.Name || utf8.RuneCountInString(entry.Name) > 64 {
			panic("AI 连接配置无效或名称重复，请检查服务端配置")
		}
		protocol := "dify"
		if entry.Platform == "ragflow" {
			protocol = "v1"
			if entry.Legacy {
				protocol = "legacy"
			}
		}
		s.Connections[entry.Name] = Connection{Platform: entry.Platform, Client: client, Protocol: protocol, BaseUrl: entry.BaseUrl}
	}
	return s
}
