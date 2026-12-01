package userservicelogic

import (
	"context"
	"errors"
	"testing"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/rpc/internal/model"
)

func TestAvatarCleanupDoesNotMaskCommittedMutation(t *testing.T) {
	cleanupErr := errors.New("avatar reconcile unavailable")
	if err := avatarCleanupResult(logx.WithContext(context.Background()), 1, nil, cleanupErr); err != nil {
		t.Fatalf("已提交删除不应因头像对账失败而报错: %v", err)
	}
	committed := &model.CommittedMutationError{Err: errors.New("cache invalidation")}
	if err := avatarCleanupResult(logx.WithContext(context.Background()), 1, committed, cleanupErr); err != nil {
		t.Fatalf("已提交更新不应因头像对账失败而报错: %v", err)
	}
	mutationErr := errors.New("mutation failed")
	if err := avatarCleanupResult(logx.WithContext(context.Background()), 1, mutationErr, cleanupErr); !errors.Is(err, cleanupErr) {
		t.Fatalf("未提交变更不应掩盖对账错误: %v", err)
	}
}
