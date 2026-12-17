package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 每次模型调用都复用测试事务。测试退出时统一回滚用户、角色和设备。
type deviceTestConn struct{ sqlx.SqlConn }

func (c deviceTestConn) TransactCtx(ctx context.Context, fn func(context.Context, sqlx.Session) error) error {
	return fn(ctx, c.SqlConn)
}

func TestDeviceScopedCRUD(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	conn := deviceTestConn{sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))}
	m := &customBizDeviceModel{db: &defaultBizDeviceModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	exec := func(q string, args ...any) sql.Result {
		t.Helper()
		result, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	key := fmt.Sprintf("device_%d", time.Now().UnixNano())
	user, err := exec("INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'test',2)", key).LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	actor := UserActor{UserId: user, DeptId: 2}
	exec(`INSERT INTO sys_role(name,code,read_data_scope,write_data_scope,export_data_scope)
 VALUES (?,?,'DEPT_AND_CHILDREN','SELF','DEPT')`, key, key)
	exec("INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES('g',?,?,'dept:2')", fmt.Sprintf("user:%d", user), key)
	if err = m.CreateDevice(ctx, actor, key, "无权创建"); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("未授予设备操作权限就能创建: %v", err)
	}
	exec(`INSERT INTO casbin_rule(ptype,v0,v1,v2,v3)
 SELECT 'p',?,'dept:2',a.path,a.method FROM sys_permission p JOIN sys_api a ON a.id=p.api_id
 WHERE p.menu_id BETWEEN 9100001 AND 9100005`, key)
	if err := m.CreateDevice(ctx, actor, key, "本人"); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO biz_device(asset_code,name,dept_id,owner_id) VALUES
 (?, '同部门',2,?),(?, '子部门',3,?),(?, '其他部门',1,?)`,
		key+"-peer", user+1, key+"-child", user+1, key+"-outside", user+1)
	find := func(code string) int64 {
		t.Helper()
		var id int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM biz_device WHERE asset_code=?", code).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	own, peer, outside := find(key), find(key+"-peer"), find(key+"-outside")
	rows, total, err := m.ListDevices(ctx, actor, key, 1, 20)
	if err != nil || total != 3 || len(rows) != 3 || rows[0].DeptId != 3 {
		t.Fatalf("列表应包含本部门和子部门: %v %d %v", rows, total, err)
	}
	rows, total, err = m.ListDevices(ctx, actor, key, math.MaxInt64, 20)
	if err != nil || total != 3 || len(rows) != 0 {
		t.Fatalf("大页码越界: %v %d %v", rows, total, err)
	}
	rows, err = m.ExportDevices(ctx, actor, key)
	if err != nil || len(rows) != 2 || rows[0].Id != peer || rows[1].Id != own {
		t.Fatalf("导出只应包含本部门: %v %v", rows, err)
	}
	if _, err := m.FindDevice(ctx, actor, outside); !errors.Is(err, ErrNotFound) {
		t.Fatalf("跨部门读取应隐藏设备: %v", err)
	}
	if err := m.UpdateDevice(ctx, actor, peer, 99, "越权"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("仅本人写入不应泄露其他同事的版本: %v", err)
	}
	if err := m.DeleteDevice(ctx, actor, outside, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("越权删除: %v", err)
	}
	if err := m.UpdateDevice(ctx, actor, own, 1, "新名称"); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateDevice(ctx, actor, own, 1, "旧编辑"); !errors.Is(err, ErrEditConflict) {
		t.Fatalf("旧版本覆盖成功: %v", err)
	}
	if err := m.DeleteDevice(ctx, actor, own, 1); !errors.Is(err, ErrEditConflict) {
		t.Fatalf("旧版本删除成功: %v", err)
	}
	exec(`UPDATE sys_role SET read_data_scope='SELF' WHERE code=?`, key)
	rows, total, err = m.ListDevices(ctx, actor, key, 1, 20)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].Id != own {
		t.Fatalf("本人范围应按归属人查询: %v %d %v", rows, total, err)
	}
	row, err := m.FindDevice(ctx, actor, own)
	if err != nil || row.OwnerId != user || row.DeptId != 2 || row.Version != 2 || row.Name != "新名称" {
		t.Fatalf("最新设备信息错误: %v %v", row, err)
	}
	if err := m.DeleteDevice(ctx, actor, own, row.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FindDevice(ctx, actor, own); !errors.Is(err, ErrNotFound) {
		t.Fatalf("已删除设备仍可见: %v", err)
	}
	if err := m.CreateDevice(ctx, actor, key, "复用编号"); !errors.Is(err, ErrDeviceCodeExists) {
		t.Fatalf("软删除后应保留编号: %v", err)
	}
	rows, total, err = m.ListDevices(ctx, actor, key, 1, 20)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("本人设备删除后仍可见其他设备: %v %d %v", rows, total, err)
	}
	exec(`INSERT INTO biz_device(asset_code,name,dept_id,owner_id)
 WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<1000)
 SELECT CONCAT(?,'-batch-',n),'批量',2,? FROM seq`, key, user)
	if rows, err := m.ExportDevices(ctx, actor, key+"-batch-"); err != nil || len(rows) != 1000 {
		t.Fatalf("导出边界: %d %v", len(rows), err)
	}
	if _, err := m.ExportDevices(ctx, actor, key); !errors.Is(err, ErrDeviceExportLimit) {
		t.Fatalf("导出 1001 行应拒绝: %v", err)
	}
}
