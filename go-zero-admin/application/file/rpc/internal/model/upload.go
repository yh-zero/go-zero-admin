package model

import (
	"context"
	"errors"
	"fmt"
	"go-zero-admin/pkg/dbschema"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var errUploadConflict = errors.New("上传登记已被领取或对象键已存在")

// RegisterUpload 先占用独立对象键，再由调用方写入存储。预留时间覆盖上传和提交预算。
func (m *customSysFileModel) RegisterUpload(ctx context.Context, file *SysFile) (int64, error) {
	res, err := m.conn.ExecCtx(ctx, `INSERT INTO sys_file_upload_intent (bucket,object_key,visibility,next_attempt_at)
        SELECT ?,?,?,DATE_ADD(NOW(), INTERVAL 2 MINUTE) FROM DUAL
        WHERE NOT EXISTS (SELECT 1 FROM sys_file WHERE bucket=? AND object_key=?)`,
		file.Bucket, file.ObjectKey, file.Visibility, file.Bucket, file.ObjectKey)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err == nil && id <= 0 {
		return 0, errUploadConflict
	}
	return id, err
}

// CommitUpload 条件删除与清理领取争用同一行。先领取则禁止发布，先提交则清理不可见。
func (m *customSysFileModel) CommitUpload(ctx context.Context, intentId int64, file *SysFile) (int64, error) {
	var id int64
	err := m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		res, err := session.ExecCtx(ctx, `DELETE FROM sys_file_upload_intent
            WHERE id=? AND bucket=? AND object_key=? AND visibility=? AND attempts=0`,
			intentId, file.Bucket, file.ObjectKey, file.Visibility)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errUploadConflict
		}
		res, err = session.ExecCtx(ctx, `INSERT INTO sys_file
            (bucket,object_key,original_name,ext,mime,size,sha256,visibility,uploader_id)
            VALUES (?,?,?,?,?,?,?,?,?)`, file.Bucket, file.ObjectKey, file.OriginalName, file.Ext,
			file.Mime, file.Size, file.Sha256, file.Visibility, file.UploaderId)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return 0, err
	}
	if err := m.DelCacheCtx(ctx, fmt.Sprintf("%s%d", cacheGozeroAdminSysFileIdPrefix, id)); err != nil {
		logx.WithContext(ctx).Errorf("文件 %d 已入库，清理缓存失败", id)
	}
	return id, nil
}

// ClaimUploadCleanup 在短事务内领取单条并预排重试。进程退出或外部调用失败均无需另写失败回执。
func (m *customSysFileModel) ClaimUploadCleanup(ctx context.Context) (*SysFileUploadIntent, error) {
	return m.claimUploadCleanup(ctx, 0)
}

// intentId 为零时按到期顺序领取，指定登记时仍须满足相同的到期和发布条件。
func (m *customSysFileModel) claimUploadCleanup(ctx context.Context, intentId int64) (*SysFileUploadIntent, error) {
	var item SysFileUploadIntent
	err := m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		query := `SELECT i.* FROM sys_file_upload_intent i WHERE i.next_attempt_at<=NOW() AND (` + dbschema.ReadyQuery + ")"
		var args []any
		if intentId != 0 {
			query += " AND i.id=?"
			args = append(args, intentId)
		}
		query += `
            AND NOT EXISTS (SELECT 1 FROM sys_file f WHERE f.bucket=i.bucket AND f.object_key=i.object_key)
            ORDER BY i.next_attempt_at,i.id LIMIT 1 FOR UPDATE SKIP LOCKED`
		err := session.QueryRowCtx(ctx, &item, query, args...)
		if err != nil {
			return err
		}
		// 领取次数只用于退避和识别迟到回执，不能证明对象已删除。
		delay := 2 << min(item.Attempts, 5)
		item.Attempts++
		_, err = session.ExecCtx(ctx, `UPDATE sys_file_upload_intent SET attempts=?,
            next_attempt_at=DATE_ADD(NOW(), INTERVAL ? MINUTE) WHERE id=?`, item.Attempts, min(delay, 60), item.Id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (m *customSysFileModel) CheckUploadCleanup(ctx context.Context, item *SysFileUploadIntent) (bool, error) {
	if item == nil || item.Id == 0 || item.Attempts == 0 {
		return false, errUploadConflict
	}
	var ok bool
	err := m.conn.QueryRowCtx(ctx, &ok, `SELECT EXISTS(SELECT 1 FROM sys_file_upload_intent i
 WHERE i.id=? AND i.attempts=? AND i.bucket=? AND i.object_key=?
 AND NOT EXISTS (SELECT 1 FROM sys_file f WHERE f.bucket=i.bucket AND f.object_key=i.object_key)
 AND (`+dbschema.ReadyQuery+"))", item.Id, item.Attempts, item.Bucket, item.ObjectKey)
	return ok, err
}

func (m *customSysFileModel) ConfirmUploadCleanup(ctx context.Context, item *SysFileUploadIntent) error {
	if item == nil || item.Id == 0 || item.Attempts == 0 {
		return errUploadConflict
	}
	// 以领取时的状态区分首次成功和复查，重复回执不能推进两个阶段。
	if !item.FirstDeletedAt.Valid {
		_, err := m.conn.ExecCtx(ctx, `UPDATE sys_file_upload_intent
			SET first_deleted_at=NOW(),next_attempt_at=DATE_ADD(NOW(), INTERVAL 2 MINUTE)
			WHERE id=? AND attempts=? AND first_deleted_at IS NULL`, item.Id, item.Attempts)
		return err
	}
	_, err := m.conn.ExecCtx(ctx, `DELETE FROM sys_file_upload_intent
		WHERE id=? AND attempts=? AND first_deleted_at IS NOT NULL`, item.Id, item.Attempts)
	return err
}
