package config

import "github.com/zeromicro/go-zero/zrpc"

type Config struct {
	zrpc.RpcServerConf
	Mysql         struct{ DataSource string }
	Connections   []Connection `json:",optional"`
	ConnectionKey string       `json:",optional"`
	AllowedBases  string       `json:",optional"`
	InstanceId    string       `json:",optional"`
	Limits        Limits
}

type Limits struct {
	RedisHost      string `json:",optional,env=GOZERO_AI_REDIS_HOST"`
	RedisPass      string `json:",optional,env=GOZERO_AI_REDIS_PASS"`
	UserConcurrent int    `json:",default=0,range=[0:100000],env=GOZERO_AI_USER_CONCURRENT"`
	AppConcurrent  int    `json:",default=0,range=[0:100000],env=GOZERO_AI_APP_CONCURRENT"`
	UserDaily      int    `json:",default=0,range=[0:100000000],env=GOZERO_AI_USER_DAILY"`
}

type Connection struct {
	Name     string
	Platform string
	BaseUrl  string `json:",optional"`
	ApiKey   string `json:",optional"`
	Legacy   bool   `json:",optional"`
}
