package svc

import (
	"strings"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/upstream"
)

type Connection struct {
	Platform string
	Client   *upstream.Client
}

type ServiceContext struct {
	Store       *model.Store
	Connections map[string]Connection
}

func NewServiceContext(c config.Config) *ServiceContext {
	s := &ServiceContext{Store: model.NewStore(sqlx.NewMysql(c.Mysql.DataSource)), Connections: make(map[string]Connection)}
	for _, entry := range c.Connections {
		if entry.BaseUrl == "" && entry.ApiKey == "" {
			continue
		}
		_, exists := s.Connections[entry.Name]
		client, err := upstream.New(upstream.Config{Platform: entry.Platform, BaseURL: entry.BaseUrl, APIKey: entry.ApiKey, Legacy: entry.Legacy})
		if err != nil || exists || entry.Name == "" || strings.TrimSpace(entry.Name) != entry.Name || utf8.RuneCountInString(entry.Name) > 64 {
			panic("AI 连接配置无效或名称重复，请检查服务端配置")
		}
		s.Connections[entry.Name] = Connection{Platform: entry.Platform, Client: client}
	}
	return s
}
