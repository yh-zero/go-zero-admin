package authservicelogic

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
)

func TestRefreshUserError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want uint32
	}{
		{model.ErrNotFound, xerr.TOKEN_EXPIRE_ERROR},
		{fmt.Errorf("查询用户失败: %w", model.ErrNotFound), xerr.TOKEN_EXPIRE_ERROR},
		{errors.New("数据库不可用"), xerr.DB_ERROR},
		{context.DeadlineExceeded, xerr.DB_ERROR},
	} {
		got, ok := xerr.AsCodeError(refreshUserError(tc.err))
		if !ok || got.GetErrCode() != tc.want {
			t.Fatalf("刷新时查询用户失败 %v，期望错误码 %d，实际 %v", tc.err, tc.want, got)
		}
	}
}
