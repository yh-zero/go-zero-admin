package model

import (
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestUploadIntentTransaction(t *testing.T) {
	dsn := os.Getenv("FILE_CLEANUP_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("需要隔离 MySQL 的 FILE_CLEANUP_TEST_MYSQL_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	conn := sqlx.NewSqlConnFromDB(db)
	m := &customSysFileModel{conn: conn, defaultSysFileModel: &defaultSysFileModel{CachedConn: sqlc.NewConnWithCache(conn, cleanupTestCache{})}}
	file := &SysFile{Bucket: "test-private", ObjectKey: uuid.NewString(), Visibility: "private"}
	defer func() {
		for _, q := range []string{"DELETE FROM sys_file_upload_intent WHERE object_key=?", "DELETE FROM sys_file WHERE object_key=?"} {
			if _, err := db.Exec(q+" AND bucket=?", file.ObjectKey, file.Bucket); err != nil {
				t.Error(err)
			}
		}
	}()
	register := func() int64 {
		t.Helper()
		id, err := m.RegisterUpload(ctx, file)
		if err != nil || id <= 0 {
			t.Fatalf("登记失败 %d %v", id, err)
		}
		return id
	}
	expire := func(id int64) {
		t.Helper()
		if _, err := db.Exec("UPDATE sys_file_upload_intent SET next_attempt_at=NOW() WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
	}
	// 另一条到期登记模拟共享测试库中的待清理任务，所有领取（含空检查）只允许访问目标 ID。
	other := &SysFile{Bucket: file.Bucket, ObjectKey: uuid.NewString(), Visibility: file.Visibility}
	otherId, err := m.RegisterUpload(ctx, other)
	if err != nil || otherId <= 0 {
		t.Fatalf("登记对照任务失败 %d %v", otherId, err)
	}
	defer func() {
		if _, err := db.Exec("DELETE FROM sys_file_upload_intent WHERE id=? AND object_key=?", otherId, other.ObjectKey); err != nil {
			t.Error(err)
		}
	}()
	expire(otherId)
	id := register()
	claim := func() (*SysFileUploadIntent, error) {
		return m.claimUploadCleanup(ctx, id)
	}
	empty := func() {
		t.Helper()
		if _, err := claim(); !errors.Is(err, ErrNotFound) {
			t.Fatalf("不应领取 %v", err)
		}
	}
	empty()
	// 负数写入无符号列触发严格模式失败，登记删除必须回滚。
	file.UploaderId = sql.NullInt64{Int64: -1, Valid: true}
	if _, err := m.CommitUpload(ctx, id, file); err == nil {
		t.Fatal("错误记录应回滚")
	}
	file.UploaderId = sql.NullInt64{Int64: 7, Valid: true}
	expire(id)
	first, err := claim()
	if err != nil || int64(first.Id) != id || first.Attempts != 1 {
		t.Fatalf("首次领取失败 %v", err)
	}
	empty()
	if _, err = m.CommitUpload(ctx, id, file); !errors.Is(err, errUploadConflict) {
		t.Fatalf("迟到提交未拒绝 %v", err)
	}
	if err = m.ConfirmUploadCleanup(ctx, first); err != nil {
		t.Fatal(err)
	}
	expire(id)
	second, err := claim()
	if err != nil || second.Attempts != 2 {
		t.Fatalf("复查失败 %v", err)
	}
	// 模拟外部操作超时后其他实例重新领取，旧回执不能删除新租约。
	expire(id)
	third, err := claim()
	if err != nil || third.Attempts != 3 {
		t.Fatalf("重领失败 %v", err)
	}
	if err = m.ConfirmUploadCleanup(ctx, second); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM sys_file_upload_intent WHERE id=?", id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("迟到回执误删 %d %v", count, err)
	}
	if err = m.ConfirmUploadCleanup(ctx, third); err != nil {
		t.Fatal(err)
	}
	// 首次领取后进程退出、第二次删除失败，都没有成功回执。第三次才首次删除成功。
	id = register()
	reclaim := func(attempt uint64) *SysFileUploadIntent {
		t.Helper()
		expire(id)
		item, err := claim()
		if err != nil || item.Attempts != attempt {
			t.Fatalf("第 %d 次领取失败 %v", attempt, err)
		}
		return item
	}
	stale := reclaim(1)
	reclaim(2)
	if err := m.ConfirmUploadCleanup(ctx, stale); err != nil {
		t.Fatal(err)
	}
	confirmed := reclaim(3)
	if err := m.ConfirmUploadCleanup(ctx, confirmed); err != nil {
		t.Fatal(err)
	}
	// 同一领取的重复回执不能视为第二次清理，也不能重置复查时间。
	if err := m.ConfirmUploadCleanup(ctx, confirmed); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sys_file_upload_intent WHERE id=? AND attempts=3
		AND next_attempt_at=DATE_ADD(first_deleted_at, INTERVAL 2 MINUTE) AND next_attempt_at>NOW()`, id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("首次成功后未保留延迟复查登记 %d %v", count, err)
	}
	empty()
	recheck := reclaim(4)
	if !recheck.FirstDeletedAt.Valid {
		t.Fatal("复查时应保留首次删除成功时间")
	}
	if err := m.ConfirmUploadCleanup(ctx, recheck); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM sys_file_upload_intent WHERE id=?", id).Scan(&count); err != nil || count != 0 {
		t.Fatalf("复查成功后未删除登记 %d %v", count, err)
	}
	id = register()
	expire(id)
	fileId, err := m.CommitUpload(ctx, id, file)
	if err != nil || fileId <= 0 {
		t.Fatalf("发布失败 %v", err)
	}
	if _, err = m.FindLive(ctx, fileId); err != nil {
		t.Fatal(err)
	}
	if _, err = m.RegisterUpload(ctx, file); !errors.Is(err, errUploadConflict) {
		t.Fatalf("重复键未拒绝 %v", err)
	}
	if err = db.QueryRow("SELECT COUNT(*) FROM sys_file_upload_intent WHERE id=?", id).Scan(&count); err != nil || count != 0 {
		t.Fatalf("发布后遗留登记 %d %v", count, err)
	}
	empty()
	if err = db.QueryRow("SELECT COUNT(*) FROM sys_file_upload_intent WHERE id=? AND attempts=0 AND next_attempt_at<=NOW()", otherId).Scan(&count); err != nil || count != 1 {
		t.Fatalf("对照任务应保持到期且未被领取 %d %v", count, err)
	}
}
