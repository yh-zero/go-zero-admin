package auditservicelogic

import (
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
)

func TestAuditEventTimeAndDepartment(t *testing.T) {
	dsn, address := os.Getenv("GOZERO_ADMIN_TEST_DSN"), os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if dsn == "" || address == "" {
		t.Skip("需要隔离的 MySQL 和 Redis")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	name := fmt.Sprintf("audit_snapshot_%d", time.Now().UnixNano())
	defer func() {
		if _, err := db.Exec("DELETE FROM sys_audit_log WHERE username=? AND module='test/snapshot'", name); err != nil {
			t.Error(err)
		}
	}()
	audit := model.NewSysAuditLogModel(sqlx.NewSqlConnFromDB(db), cache.CacheConf{
		{RedisConf: redis.RedisConf{Host: address, Type: "node"}, Weight: 1},
	})
	service := &svc.ServiceContext{SysAuditLogModel: audit}
	create := NewCreateAuditLogLogic(ctx, service)
	list := NewGetAuditLogListLogic(ctx, service)
	// 刻意晚于操作时间入库，查询区间只包含事件实际结束的那一秒。
	ended := time.Now().Add(-2 * time.Hour).Unix()
	for i, tc := range []struct {
		user, dept int64
		recorded   bool
	}{
		{7, 42, true}, {7, 0, true}, {0, 0, false},
	} {
		at := ended + int64(i)
		_, err := create.CreateAuditLog(&adminpb.CreateAuditLogRequest{
			Actor: &adminpb.Actor{UserId: tc.user, DeptId: tc.dept, Username: name}, Module: "test/snapshot", Action: "update",
			Method: "POST", Path: "/v1/test/snapshot", Result: 1, OccurredAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := list.GetAuditLogList(&adminpb.GetAuditLogListRequest{Username: name, StartTime: at, EndTime: at})
		if err != nil || resp.GetPage().GetTotal() != 1 || len(resp.List) != 1 {
			t.Fatalf("无法按操作时间查询审计记录: %v", err)
		}
		row := resp.List[0]
		if row.CreatedAt != at || (row.DeptId != nil) != tc.recorded || row.GetDeptId() != tc.dept {
			t.Fatal("审计列表丢失操作部门或事件时间")
		}
		count := 0
		err = audit.WalkExportAudit(ctx, model.AuditLogListFilter{Username: name, StartTime: at, EndTime: at}, func(record *model.AuditLogRow) error {
			count++
			if record.Id != row.Id || record.CreatedAt != at || record.DeptId.Valid != tc.recorded || record.DeptId.Int64 != tc.dept {
				return fmt.Errorf("导出字段与审计快照不一致")
			}
			return nil
		})
		if err != nil || count != 1 {
			t.Fatalf("按事件时间导出失败: %v, %d", err, count)
		}
	}
	// 兼容升级期间尚未提供时间的旧调用。
	request := &adminpb.CreateAuditLogRequest{Actor: &adminpb.Actor{Username: name}, Module: "test/snapshot", Action: "legacy", Path: "/legacy", Result: 1}
	if _, err := create.CreateAuditLog(request); err != nil {
		t.Fatal(err)
	}
	var recent int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_audit_log WHERE username=? AND action='legacy' AND created_at BETWEEN NOW()-INTERVAL 1 MINUTE AND NOW()", name).Scan(&recent); err != nil || recent != 1 {
		t.Fatalf("旧客户端的审计时间未使用数据库默认值: %d %v", recent, err)
	}
	request.OccurredAt = -1
	if _, err := create.CreateAuditLog(request); err == nil {
		t.Fatal("负事件时间应拒绝")
	}
}
