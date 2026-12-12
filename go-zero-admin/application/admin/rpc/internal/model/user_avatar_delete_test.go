package model

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestCheckDeleteAvatar(t *testing.T) {
	owner := userDataScope{actor: UserActor{UserId: 7}, self: true}
	user := &SysUser{Id: 7, AvatarFileId: sql.NullInt64{Int64: 9, Valid: true}}
	denied := userDataScope{}
	if err := denied.checkDelete(t.Context(), nil, user, false); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("越权不能透露头像状态：%v", err)
	}
	if err := owner.checkDelete(t.Context(), nil, user, false); !errors.Is(err, ErrAvatarReleaseUnavailable) {
		t.Fatalf("无法释放头像时应拒绝删除：%v", err)
	}
	if err := owner.checkDelete(t.Context(), nil, user, true); err != nil {
		t.Fatal(err)
	}
	user.DeletedAt.Valid = true
	if err := owner.checkDelete(t.Context(), nil, user, false); !errors.Is(err, sqlx.ErrNotFound) {
		t.Fatalf("已删除用户应保留重试语义：%v", err)
	}
	user.DeletedAt.Valid = false
	for _, id := range []sql.NullInt64{{}, {Valid: true}} {
		user.AvatarFileId = id
		if err := owner.checkDelete(t.Context(), nil, user, false); err != nil {
			t.Fatalf("未绑定头像应允许正常删除：%v", err)
		}
	}
}
