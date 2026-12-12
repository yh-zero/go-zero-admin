package model

import (
	"context"
	"errors"
	"fmt"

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
		query := `SELECT i.* FROM sys_file_upload_intent i WHERE i.next_attempt_at<=NOW()`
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
		// 两次清理至少间隔两分钟，后续失败逐步退避到每小时一次。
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

func (m *customSysFileModel) ConfirmUploadCleanup(ctx context.Context, item *SysFileUploadIntent) error {
	// 首次删除成功也保留一次复查，覆盖存储端在请求超时后才完成的写入。
	if item.Attempts < 2 {
		return nil
	}
	_, err := m.conn.ExecCtx(ctx, `DELETE FROM sys_file_upload_intent WHERE id=? AND attempts=?`, item.Id, item.Attempts)
	return err
}
