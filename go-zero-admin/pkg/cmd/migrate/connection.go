package main

import (
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// 预检只使用数据库连接，不能用会创建版本表的迁移驱动。连接参数沿用该驱动的 URL 约定。
func openPreflightDB(dsn string) (*sql.DB, error) {
	var tlsConfig *tls.Config
	if index := strings.LastIndexByte(dsn, '?'); index > strings.LastIndexByte(dsn, '/') {
		params, err := url.ParseQuery(dsn[index+1:])
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(params.Get("tls")) {
		case "", "0", "1", "true", "false", "skip-verify":
			// 内建 TLS 模式由 go-sql-driver 解析。
		default:
			tlsConfig, err = preflightTLS(params)
			if err != nil {
				return nil, err
			}
			params.Del("tls")
		}
		for _, table := range params["x-migrations-table"] {
			if table != "" && table != "schema_migrations" {
				return nil, errors.New("迁移版本表必须是 schema_migrations")
			}
		}
		for name := range params {
			if strings.HasPrefix(name, "x-") {
				params.Del(name)
			}
		}
		dsn = dsn[:index] + "?" + params.Encode()
	}
	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	if config.User, err = url.QueryUnescape(config.User); err != nil {
		return nil, err
	}
	if config.Passwd, err = url.QueryUnescape(config.Passwd); err != nil {
		return nil, err
	}
	if tlsConfig != nil {
		config.TLS = tlsConfig
	}
	connector, err := mysql.NewConnector(config)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(connector), nil
}

func preflightTLS(params url.Values) (*tls.Config, error) {
	pem, err := os.ReadFile(params.Get("x-tls-ca"))
	if err != nil {
		return nil, err
	}
	config := &tls.Config{RootCAs: x509.NewCertPool()}
	if !config.RootCAs.AppendCertsFromPEM(pem) {
		return nil, errors.New("迁移连接 CA 无效")
	}
	if cert, key := params.Get("x-tls-cert"), params.Get("x-tls-key"); cert != "" || key != "" {
		pair, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return nil, err
		}
		config.Certificates = []tls.Certificate{pair}
	}
	if value := params.Get("x-tls-insecure-skip-verify"); value != "" {
		config.InsecureSkipVerify, err = strconv.ParseBool(value)
		if err != nil {
			return nil, err
		}
	}
	return config, nil
}
