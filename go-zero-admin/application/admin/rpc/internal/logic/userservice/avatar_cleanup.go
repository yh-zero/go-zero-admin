package userservicelogic

import (
	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/rpc/internal/model"
)

// 头像对账是提交后的派生数据处理，不能把已提交的用户变更误报为失败。
func avatarCleanupResult(logger logx.Logger, userID int64, mutationErr, cleanupErr error) error {
	if cleanupErr == nil {
		return nil
	}
	if model.MutationCommitted(mutationErr) {
		logger.Errorf("user mutation committed but avatar reconciliation failed: user_id=%d", userID)
		return nil
	}
	return cleanupErr
}
