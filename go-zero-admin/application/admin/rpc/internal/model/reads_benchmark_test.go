package model

import (
	"database/sql"
	"os"
	"strconv"
	"testing"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"

	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/test/benchutil"
)

// 只访问专用基准库，四条路径共用同一只读事务和初始化数据快照。
func BenchmarkAdminReads(b *testing.B) {
	dsn := os.Getenv("GOZERO_BENCH_DSN")
	if dsn == "" {
		b.Skip("使用 data/scripts/benchmark.ps1 -Database 准备隔离库")
	}
	sqlx.DisableLog()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		b.Fatal("基准库配置无效")
	}
	defer db.Close()
	ctx := b.Context()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		b.Fatal("无法建立隔离库只读事务")
	}
	defer tx.Rollback()
	conn := &accessReadCounter{SqlConn: sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))}
	cc := sqlc.NewConnWithCache(conn, nil)
	users := &customSysUserModel{defaultSysUserModel: &defaultSysUserModel{CachedConn: cc}}
	menus := &customSysMenuModel{&defaultSysMenuModel{CachedConn: cc}}
	depts := &customSysDeptModel{&defaultSysDeptModel{CachedConn: cc}}
	run := func(name string, read func() (int, error)) {
		b.Run(name, func(b *testing.B) {
			var queries, rows int
			benchutil.Measure(b, func() {
				conn.queries = 0
				n, err := read()
				if err != nil || n == 0 || conn.queries == 0 {
					b.Fatalf("读取基准数据失败，行数 %d，SQL 次数 %d，错误 %v", n, conn.queries, err)
				}
				queries += conn.queries
				rows = n
			})
			// Measure 的一次预热也经过计数器。
			b.ReportMetric(float64(queries)/float64(b.N+1), "SQL/op")
			b.ReportMetric(float64(rows), "rows/op")
		})
	}
	run("AccessContext", func() (int, error) {
		access, err := users.ResolveAccessContext(ctx, 1, nil)
		if err != nil || access.ResolvedDeptID == nil || *access.ResolvedDeptID != 1 || len(access.Allowed) != 0 {
			return 0, err
		}
		return 1, nil
	})
	run("MyMenus", func() (int, error) {
		list, err := menus.ListMenusByUser(ctx, 1, 1)
		return len(list), err
	})
	run("DeptTree", func() (int, error) {
		list, err := depts.ListDeptTree(ctx, 1)
		return len(list), err
	})
	run("UserPage20", func() (int, error) {
		list, _, err := users.ListUserPage(ctx, UserListFilter{Actor: UserActor{UserId: 1, DeptId: 1}}, 1, 20)
		return len(list), err
	})
}

func BenchmarkAdminStorage(b *testing.B) {
	db, cfg := benchutil.Storage(b)
	ctx := b.Context()
	conn := &accessReadCounter{SqlConn: sqlx.NewSqlConnFromDB(db)}
	users := NewSysUserModel(conn, cfg)
	b.Run("ScopedUserDetail", func(b *testing.B) {
		benchutil.Measure(b, func() {
			user, _, err := users.FindScopedUserDetail(ctx, 1, UserActor{UserId: 1, DeptId: 1})
			if err != nil || user.Id != 1 {
				b.Fatal("读取带数据范围的用户详情失败")
			}
		})
	})
	// 详情需要实时校验范围，单独测量按 ID 查用户的缓存命中。
	b.Run("UserCacheHit", func(b *testing.B) {
		if _, err := users.FindOne(ctx, 1); err != nil {
			b.Fatal("用户缓存预热失败")
		}
		conn.queries = 0
		benchutil.Measure(b, func() {
			user, err := users.FindOne(ctx, 1)
			if err != nil || user.Id != 1 || conn.queries != 0 {
				b.Fatal("未命中用户主键缓存")
			}
		})
		b.ReportMetric(0, "SQL/op")
	})
	audit := NewSysAuditLogModel(conn, cfg)
	event := &SysAuditLog{Module: "benchmark", Action: "read", Method: "GET", Path: "/bench", Result: 1}
	b.Run("AuditInsert", func(b *testing.B) {
		benchutil.Measure(b, func() {
			if err := audit.InsertEvent(ctx, event, 0); err != nil {
				b.Fatal("审计事件写入失败")
			}
		})
	})
	measureExport := func(b *testing.B, action string) {
		want, err := strconv.Atoi(os.Getenv("GOZERO_BENCH_EXPORT_ROWS"))
		if err != nil || want < 1 || want > exportcsv.MaxRows {
			b.Fatal("导出基准样本数无效")
		}
		filter := AuditLogListFilter{Module: "benchmark-export", Action: action}
		benchutil.Measure(b, func() {
			// 与 RPC 一样读完整份快照，仅在出现第 MaxRows+1 行时拒绝导出。
			var rows []*AuditLogRow
			err := audit.WalkExportAudit(ctx, filter, func(row *AuditLogRow) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if len(rows) >= exportcsv.MaxRows {
					return exportcsv.ErrTooManyRows
				}
				rows = append(rows, row)
				return nil
			})
			if err != nil || len(rows) != want {
				b.Fatalf("导出审计快照不完整，预期 %d 行，实际 %d 行，错误 %v", want, len(rows), err)
			}
		})
		b.ReportMetric(float64(want), "rows/op")
	}
	// 同一份数据分别覆盖联合索引精确匹配和仅按模块筛选的导出。
	b.Run("AuditExport", func(b *testing.B) { measureExport(b, "read") })
	b.Run("AuditExportModuleOnly", func(b *testing.B) { measureExport(b, "") })
}
