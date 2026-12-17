package config

import (
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
)

type Config struct {
	rest.RestConf

	SessionRedisMaxIdleConns int `json:",default=0,range=[0:2147483647],env=GOZERO_SESSION_REDIS_MAX_IDLE_CONNS"`

	AdminRpc           zrpc.RpcClientConf
	FileRpc            *zrpc.RpcClientConf `json:",optional"`
	DisableFileService bool                `json:",optional,env=GOZERO_DISABLE_FILE_SERVICE"`
	DisableAiService   bool                `json:",optional,env=GOZERO_DISABLE_AI_SERVICE"`
	TenantRpc          *zrpc.RpcClientConf `json:",optional"`
	AppRpc             *zrpc.RpcClientConf `json:",optional"`
	AiRpc              *zrpc.RpcClientConf `json:",optional"`
	Redis              redis.RedisConf
	TrustedProxies     []string `json:",optional"`
	Auth               struct {
		AccessSecret string
		AccessExpire int64
	}
}
