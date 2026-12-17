package config

import "github.com/zeromicro/go-zero/zrpc"

type Config struct {
	zrpc.RpcServerConf
	Mysql         struct{ DataSource string }
	Connections   []Connection `json:",optional"`
	ConnectionKey string       `json:",optional"`
	AllowedBases  string       `json:",optional"`
	InstanceId    string       `json:",optional"`
}

type Connection struct {
	Name     string
	Platform string
	BaseUrl  string `json:",optional"`
	ApiKey   string `json:",optional"`
	Legacy   bool   `json:",optional"`
}
