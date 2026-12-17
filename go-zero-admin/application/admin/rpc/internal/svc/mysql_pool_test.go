package svc

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 只替换底层建连，使用 database/sql 真实的连接借还和回收逻辑。
type poolTestConnector struct{ driver.Connector }
type poolTestConn struct{ driver.Conn }

func (poolTestConnector) Connect(context.Context) (driver.Conn, error) { return poolTestConn{}, nil }
func (poolTestConn) Close() error                                      { return nil }

func TestConfigureMysqlPool(t *testing.T) {
	db := sql.OpenDB(poolTestConnector{})
	defer db.Close()
	conn := sqlx.NewSqlConnFromDB(db)
	for _, idle := range []int{4, 0, 16} {
		if err := configureMysqlPool(conn, 16, idle); err != nil {
			t.Fatal(err)
		}
		if got := db.Stats().MaxOpenConnections; got != 16 {
			t.Fatalf("最大连接数为 %d，预期 16", got)
		}
		var conns []*sql.Conn
		for range 16 {
			c, err := db.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			conns = append(conns, c)
		}
		for _, c := range conns {
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if got := db.Stats().Idle; got != idle {
			t.Fatalf("归还后空闲连接数为 %d，预期 %d", got, idle)
		}
	}
}

func TestMysqlPoolDefaultsAndErrors(t *testing.T) {
	// 省略参数或配置不合法时均不应调用 RawDB 触发连接。
	if err := configureMysqlPool(nil, 0, 0); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ open, idle int }{{-1, 0}, {16, -1}, {0, 1}, {16, 17}} {
		if err := configureMysqlPool(nil, tc.open, tc.idle); err == nil {
			t.Fatalf("接受了无效的连接池配置 %d/%d", tc.open, tc.idle)
		}
	}
	if err := configureMysqlPool(sqlx.NewMysql("invalid-dsn"), 16, 4); err == nil {
		t.Fatal("获取底层连接池失败时应阻止启动")
	}
}
