package notificationservicelogic

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/xerr"
)

func TestNotificationError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want uint32
	}{
		{fmt.Errorf("查询通知: %w", context.Canceled), xerr.REQUEST_CANCELED},
		{context.DeadlineExceeded, xerr.REQUEST_TIMEOUT},
		{errors.New("查询失败"), xerr.DB_ERROR},
		{sqlx.ErrNotFound, xerr.NOT_FOUND},
		{errors.New("缺少操作者"), xerr.REQUEST_PARAM_ERROR},
	} {
		if ce, ok := xerr.AsCodeError(notificationError(tc.err)); !ok || ce.GetErrCode() != tc.want {
			t.Errorf("错误 %v 应返回业务码 %d，实际错误 %v", tc.err, tc.want, ce)
		}
	}
}
