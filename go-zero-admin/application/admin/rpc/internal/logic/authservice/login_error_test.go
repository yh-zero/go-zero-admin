package authservicelogic

import (
	"errors"
	"testing"

	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/pkg/xerr"
)

func TestLoginFailureErrorMapping(t *testing.T) {
	for _, item := range []struct {
		err  error
		code uint32
	}{
		{model.ErrUserDisabled, xerr.USER_DISABLED},
		{model.ErrNotFound, xerr.USER_NOT_FOUND},
		{errors.New("database unavailable"), xerr.DB_ERROR},
	} {
		got, ok := xerr.AsCodeError(loginFailureError(item.err))
		if !ok || got.GetErrCode() != item.code {
			t.Fatalf("错误映射不正确: err=%v code=%v", item.err, got)
		}
	}
}
