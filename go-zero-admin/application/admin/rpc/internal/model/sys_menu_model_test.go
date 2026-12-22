package model

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestUserMenusAndPermCodes(t *testing.T) {
	db, _ := permissionTestDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	conn := &accessReadCounter{SqlConn: sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))}
	menus := &customSysMenuModel{&defaultSysMenuModel{CachedConn: sqlc.NewConnWithCache(conn, permissionTestCache{})}}
	exec := func(query string, args ...any) int64 {
		t.Helper()
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	user := time.Now().UnixNano()
	subject := fmt.Sprintf("user:%d", user)
	code := fmt.Sprintf("menu_%d", user)
	global := exec("INSERT INTO sys_role(name,code) VALUES ('global',?)", code)
	local := exec("INSERT INTO sys_role(name,code) VALUES ('local',?)", code+"_local")
	exec(`INSERT INTO casbin_rule(ptype,v0,v1,v2) VALUES ('g',?,?,'*'),('g',?,?,'dept:1'),('p',?,?,'dept:2')`,
		subject, code, subject, code+"_local", subject, code+"_local")
	page := exec("INSERT INTO sys_menu(title,type,sort,perm_code) VALUES ('page',2,1,'ignore')")
	shared := exec("INSERT INTO sys_menu(title,type,perm_code,visible) VALUES ('shared',3,'read',0)")
	duplicate := exec("INSERT INTO sys_menu(title,type,perm_code) VALUES ('duplicate',3,'read')")
	edit := exec("INSERT INTO sys_menu(title,type,perm_code) VALUES ('edit',3,'edit')")
	empty := exec("INSERT INTO sys_menu(title,type) VALUES ('empty',3)")
	exec(`INSERT INTO sys_role_menu(role_id,menu_id) VALUES (?,?),(?,?),(?,?),(?,?),(?,?),(?,?)`,
		global, page, global, shared, local, shared, local, duplicate, local, edit, local, empty)

	check := func(userID, deptID int64, wantIDs []int64, wantCodes ...string) {
		t.Helper()
		conn.queries = 0
		rows, err := menus.ListMenusByUser(ctx, userID, deptID)
		var ids []int64
		for _, row := range rows {
			ids = append(ids, row.Id)
		}
		if err != nil || conn.queries != 1 || !slices.Equal(ids, wantIDs) {
			t.Fatalf("菜单 %v，预期 %v，SQL 次数 %d，错误 %v", ids, wantIDs, conn.queries, err)
		}
		conn.queries = 0
		codes, err := menus.ListPermCodesByUser(ctx, userID, deptID)
		slices.Sort(codes)
		if err != nil || conn.queries != 1 || codes == nil || !slices.Equal(codes, wantCodes) {
			t.Fatalf("按钮权限 %v，预期 %v，SQL 次数 %d，错误 %v", codes, wantCodes, conn.queries, err)
		}
	}
	check(user+1, 1, nil)
	check(user, 2, []int64{shared, page}, "read")
	check(user, 1, []int64{shared, duplicate, edit, empty, page}, "edit", "read")
	exec("UPDATE sys_menu SET status=2 WHERE id=?", edit)
	exec("UPDATE sys_menu SET deleted_at=NOW() WHERE id=?", duplicate)
	check(user, 1, []int64{shared, empty, page}, "read")
	exec("UPDATE sys_role SET status=2 WHERE id=?", global)
	check(user, 1, []int64{shared, empty}, "read")
	exec("DELETE FROM casbin_rule WHERE ptype='g' AND v0=? AND v2='dept:1'", subject)
	check(user, 1, nil)
	exec("UPDATE sys_role SET status=1,deleted_at=NOW() WHERE id=?", global)
	check(user, 1, nil)
}
