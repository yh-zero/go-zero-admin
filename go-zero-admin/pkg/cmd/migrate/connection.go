package main

import (
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4/database"
)

// 写操作必须实际取得 MySQL 锁，不能让驱动的 x-no-lock 选项跳过互斥。
func requireMigrationLock(dsn string) error {
	// 与 go-sql-driver 一致，从数据库名后开始解析参数，避免误读凭据中的问号。
	_, raw, _ := strings.Cut(dsn[strings.LastIndexByte(dsn, '/')+1:], "?")
	params, err := url.ParseQuery(raw)
	if err != nil {
		return errors.New("无法解析迁移数据库参数")
	}
	for _, value := range params["x-no-lock"] {
		if value == "" {
			continue
		}
		if disabled, err := strconv.ParseBool(value); err != nil || disabled {
			return errors.New("迁移写操作不允许关闭数据库锁，请移除 x-no-lock 或设为 false")
		}
	}
	return nil
}

var errMigrationStateChanged = errors.New("预检后数据库状态已变化")

type checkedDriver struct {
	database.Driver
	plan migrationPlan
}

func openMigrationDriver(dsn string, plan migrationPlan) (database.Driver, error) {
	if err := requireMigrationLock(dsn); err != nil {
		return nil, err
	}
	db, err := database.Open(mysqlURL(dsn))
	if err != nil {
		return nil, err
	}
	return checkedDriver{Driver: db, plan: plan}, nil
}

// Force 加锁后直接写版本，因此所有写操作都在驱动取得锁后、报告成功前复核起点。
// 复核失败时迁移器尚未接管锁，必须在此释放。
func (d checkedDriver) Lock() error {
	if err := d.Driver.Lock(); err != nil {
		return err
	}
	version, dirty, err := d.Driver.Version()
	if err != nil {
		err = fmt.Errorf("持锁复核迁移版本失败: %w", err)
	} else if version != int(d.plan.start) || dirty != d.plan.dirty {
		err = fmt.Errorf("%w，预检 version=%d dirty=%t，当前 version=%d dirty=%t，请重新核对", errMigrationStateChanged, d.plan.start, d.plan.dirty, version, dirty)
	} else if d.plan.recheck != nil {
		err = d.plan.recheck()
	}
	if err == nil {
		return nil
	}
	return errors.Join(err, d.Driver.Unlock())
}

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
