package userservicelogic

import (
	"testing"

	"go-zero-admin/pkg/xerr"
)

func TestValidateNewPasswordPolicy(t *testing.T) {
	for _, password := range []string{"Admin@123456", "用户密码abc123", "😀😀😀😀abc1", "abcdefg１"} {
		if err := validateNewPassword(password); err != nil {
			t.Fatalf("合法密码被拒绝: %q: %v", password, err)
		}
	}
	for _, password := range []string{"abcdefg", "abcdefgh", "12345678", "Abc123", "😀😀😀😀ab1", "abcdefⅫ", "abcdef²"} {
		err := validateNewPassword(password)
		if err == nil {
			t.Fatalf("弱密码被接受: %q", password)
			continue
		}
		if codeErr, ok := xerr.AsCodeError(err); !ok || codeErr.GetErrCode() != xerr.PASSWORD_TOO_WEAK {
			t.Fatalf("弱密码错误码不正确: %q: %v", password, err)
		}
	}
}
