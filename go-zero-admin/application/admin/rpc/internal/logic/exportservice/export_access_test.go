package exportservicelogic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

func TestExportedUserRowsReadsStoredCSV(t *testing.T) {
	header := "\uFEFF" + strings.Join(userExportHeader, ",") + "\n"
	record := "8,test,2,\"姓名,带\n换行\",nick,,,1,2026-01-01\n"
	rows, err := exportedUserRows(&model.ExportTaskRow{ResultContent: header + record, TotalRows: 1})
	if err != nil || len(rows) != 1 || rows[0] != (model.ExportedUser{Id: 8, DeptId: 2}) {
		t.Fatalf("历史 CSV 用户归属读取失败：%v", err)
	}
	for _, invalid := range []model.ExportTaskRow{
		{ResultContent: header + record}, {ResultContent: header, TotalRows: 1},
		{ResultContent: "id,dept_id\n8,2\n", TotalRows: 1},
		{ResultContent: header + "8,test,bad,,,,,1,date\n", TotalRows: 1},
		{ResultContent: header + "8,test\n", TotalRows: 1},
	} {
		if _, err := exportedUserRows(&invalid); !errors.Is(err, model.ErrDataScopeDenied) {
			t.Fatal("无法证明归属的历史 CSV 必须拒绝下载")
		}
	}
}

// 所有夹具和下载时的读事务共用测试事务，结束后一并回滚。
type exportFixtureConn struct {
	sqlx.SqlConn
	session sqlx.Session
}

func (c exportFixtureConn) TransactCtx(ctx context.Context, fn func(context.Context, sqlx.Session) error) error {
	return fn(ctx, c.session)
}

func TestExportTaskOwnerDepartmentAndDownloadScope(t *testing.T) {
	dsn := os.Getenv("GOZERO_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("需要隔离的 GOZERO_ADMIN_TEST_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	rollback := errors.New("回滚导出夹具")
	err = sqlx.NewSqlConnFromDB(db).TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		conn := exportFixtureConn{sqlx.NewSqlConnFromSession(s), s}
		tasks := model.NewExportTaskModel(conn)
		service := &svc.ServiceContext{DB: conn, ExportTaskModel: tasks}
		tag := fmt.Sprintf("export_%d", time.Now().UnixNano())
		exec := func(q string, args ...any) int64 {
			t.Helper()
			res, err := s.ExecCtx(ctx, q, args...)
			if err != nil {
				t.Fatal(err)
			}
			id, err := res.LastInsertId()
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		user := exec("INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'test',1)", tag)
		peer := exec("INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,'test',1)", tag+"_peer")
		exec("INSERT INTO sys_role(name,code,data_scope,export_data_scope) VALUES (?,?,'ALL','DEPT')", tag, tag)
		exec("INSERT INTO casbin_rule(ptype,v0,v1,v2,v3) VALUES ('g',?,?,'dept:1',''),('p',?,'dept:1','/v1/sys/export/tasks','POST')",
			fmt.Sprintf("user:%d", user), tag, tag)
		owner := &adminpb.Actor{UserId: user, DeptId: 1}
		other := &adminpb.Actor{UserId: peer, DeptId: 1}
		switched := &adminpb.Actor{UserId: user, DeptId: 2}
		csv := "\uFEFF" + strings.Join(userExportHeader, ",") + fmt.Sprintf("\n%d,peer,1,,,,,1,date\n", peer)
		id := exec("INSERT INTO sys_export_task(type,status,created_by,dept_id,total_rows,result_content) VALUES ('users','succeeded',?,1,1,?)", user, csv)
		audit := exec("INSERT INTO sys_export_task(type,status,created_by,dept_id,result_content) VALUES ('audit','succeeded',?,1,'audit')", user)
		exec("INSERT INTO sys_export_task(type,created_by,dept_id) VALUES ('audit',?,2),('audit',?,1)", user, peer)
		download := func(actor *adminpb.Actor, taskID int64) (*adminpb.DownloadExportTaskResponse, error) {
			return NewDownloadExportTaskLogic(ctx, service).DownloadExportTask(&adminpb.DownloadExportTaskRequest{Actor: actor, Id: taskID})
		}
		requireCode := func(err error, code uint32) {
			t.Helper()
			if e, ok := xerr.AsCodeError(err); !ok || e.GetErrCode() != code {
				t.Fatalf("错误码预期 %d，实际 %v", code, err)
			}
		}
		list, err := NewListExportTasksLogic(ctx, service).ListExportTasks(&adminpb.ListExportTasksRequest{Actor: owner})
		if err != nil || len(list.GetList()) != 2 || list.GetPage().GetTotal() != 2 {
			t.Fatalf("列表及总数应仅含本人当前部门的两项任务：%v", err)
		}
		for _, actor := range []*adminpb.Actor{other, switched} {
			for _, taskID := range []int64{id, audit} {
				_, err := NewGetExportTaskLogic(ctx, service).GetExportTask(&adminpb.GetExportTaskRequest{Actor: actor, Id: taskID})
				requireCode(err, xerr.NOT_FOUND)
				_, err = download(actor, taskID)
				requireCode(err, xerr.NOT_FOUND)
			}
		}
		result, err := download(owner, id)
		if err != nil || result.GetContent() != csv {
			t.Fatalf("当前部门的合法用户导出应保留原始文件：%v", err)
		}
		exec("UPDATE sys_role SET export_data_scope='SELF' WHERE code=?", tag)
		_, err = download(owner, id)
		requireCode(err, xerr.PERMISSION_DENIED)
		exec("UPDATE sys_role SET export_data_scope='DEPT' WHERE code=?", tag)
		exec("UPDATE sys_user SET dept_id=2 WHERE id=?", peer)
		_, err = download(owner, id)
		requireCode(err, xerr.PERMISSION_DENIED)
		exec("UPDATE sys_user SET dept_id=1 WHERE id=?", peer)
		exec("UPDATE sys_export_task SET result_content=? WHERE id=?", strings.Replace(csv, ",peer,1,", ",peer,2,", 1), id)
		_, err = download(owner, id)
		requireCode(err, xerr.PERMISSION_DENIED)
		exec("DELETE FROM casbin_rule WHERE ptype='p' AND v0=?", tag)
		exec("UPDATE sys_export_task SET total_rows=0,result_content=? WHERE id=?", strings.Join(userExportHeader, ",")+"\n", id)
		_, err = download(owner, id)
		requireCode(err, xerr.PERMISSION_DENIED)
		result, err = download(owner, audit)
		if err != nil || result.GetContent() != "audit" {
			t.Fatalf("本人同部门的审计任务应保留独立下载行为：%v", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
