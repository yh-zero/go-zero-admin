package svc

import (
	"context"
	"errors"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"go-zero-admin/application/file/rpc/internal/model"
)

// RunUploadCleanup 每次领取一个过期登记，存储调用不占用数据库事务。
func (s *ServiceContext) RunUploadCleanup(parent context.Context) bool {
	ctx, cancel := context.WithTimeout(parent, 40*time.Second)
	defer cancel()
	item, err := s.SysFileModel.ClaimUploadCleanup(ctx)
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) && parent.Err() == nil {
			logx.WithContext(ctx).Error("领取待清理上传登记失败")
		}
		return false
	}
	// 领取后库可能开始迁移，或登记已被其他实例接管。外部删除前再核对一次。
	ok, err := s.SysFileModel.CheckUploadCleanup(ctx, item)
	if err != nil || !ok {
		return false
	}
	if err := s.Store.DeleteFromBucket(ctx, item.Bucket, item.ObjectKey); err != nil {
		logx.WithContext(ctx).Errorf("上传登记 %d 第 %d 次清理失败，等待重试", item.Id, item.Attempts)
		return false
	}
	if err := s.SysFileModel.ConfirmUploadCleanup(ctx, item); err != nil {
		logx.WithContext(ctx).Errorf("上传登记 %d 清理回执失败，等待重试", item.Id)
		return false
	}
	return true
}
