package svc

import (
	"context"
	"sync"

	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"

	"go-zero-admin/application/tenant/rpc/internal/config"
	"go-zero-admin/application/tenant/rpc/internal/model"
)

type ServiceContext struct {
	Config    config.Config
	Creations *Creations
	Redis     *redis.Redis

	TenantRegistryModel model.TenantRegistryModel
}

// 先预留名额再写入登记，满载时不会产生无人处理的 creating 记录。
type Creations struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup
	count   int
}

func NewCreations() *Creations {
	ctx, cancel := context.WithCancel(context.Background())
	return &Creations{ctx: ctx, cancel: cancel}
}

func (c *Creations) Reserve() (context.Context, func(), bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil || c.count >= 2 {
		return nil, nil, false
	}
	c.count++
	c.running.Add(1)
	return c.ctx, func() {
		c.mu.Lock()
		c.count--
		c.mu.Unlock()
		c.running.Done()
	}, true
}

func (c *Creations) Stop() {
	c.mu.Lock()
	c.cancel()
	c.mu.Unlock()
	c.running.Wait()
}

func NewServiceContext(c config.Config) *ServiceContext {
	conn := sqlx.NewMysql(c.Mysql.DataSource)
	rdb := redis.MustNewRedis(c.CacheRedis[0].RedisConf)
	return &ServiceContext{
		Config:              c,
		Creations:           NewCreations(),
		Redis:               rdb,
		TenantRegistryModel: model.NewTenantRegistryModel(conn, c.CacheRedis),
	}
}
