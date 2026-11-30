package userservicelogic

import (
	"go-zero-admin/pkg/xerr"
	"unicode"
	"unicode/utf8"
)

func validateNewPassword(password string) error {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 8 || len(password) > 72 {
		return xerr.NewErrCode(xerr.PASSWORD_TOO_WEAK)
	}
	var hasLetter, hasDigit bool
	for _, r := range password {
		hasLetter = hasLetter || unicode.IsLetter(r)
		hasDigit = hasDigit || unicode.IsDigit(r)
	}
	if !hasLetter || !hasDigit {
		return xerr.NewErrCode(xerr.PASSWORD_TOO_WEAK)
	}
	return nil
}
