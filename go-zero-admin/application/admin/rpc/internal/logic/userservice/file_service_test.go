package userservicelogic

import (
	"context"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/xerr"
)

type avatarPatchStub struct {
	model.SysUserModel
	calls int
}

func (m *avatarPatchStub) UpdatePartial(_ context.Context, _ int64, _ model.UserActor, p model.UserPatch) error {
	m.calls++
	if p.AvatarFileId != nil || p.Nickname == nil {
		return model.ErrInvalidMutation
	}
	return nil
}

func (m *avatarPatchStub) DeleteWithRoles(_ context.Context, _ int64, _ model.UserActor, canReleaseAvatar bool) error {
	if canReleaseAvatar {
		return model.ErrInvalidMutation
	}
	return model.ErrAvatarReleaseUnavailable
}

func TestDeleteUserWithDisabledFileService(t *testing.T) {
	s := &svc.ServiceContext{SysUserModel: &avatarPatchStub{}}
	_, err := NewDeleteUserLogic(t.Context(), s).DeleteUser(&adminpb.DeleteUserRequest{UserId: 9, Actor: &adminpb.Actor{UserId: 7}})
	if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != xerr.SERVICE_UNAVAILABLE || ce.GetErrMsg() != model.ErrAvatarReleaseUnavailable.Error() {
		t.Fatalf("删除已绑定头像用户应在撤销会话前返回明确错误：%v", err)
	}
}

func TestDisabledFileAvatar(t *testing.T) {
	m := &avatarPatchStub{}
	s := &svc.ServiceContext{SysUserModel: m}
	ctx := t.Context()
	a := &adminpb.Actor{UserId: 7}
	if ResolveAvatarURL(ctx, s, 9, a) != "" {
		t.Fatal("关闭后不得返回头像地址")
	}
	if err := ReconcileUserAvatar(ctx, s, 7, a); err != nil {
		t.Fatal(err)
	}
	nick := "new"
	p := model.UserPatch{OwnAccount: true, Nickname: &nick}
	if err := UpdateUserWithAvatar(ctx, s, 7, a, p); err != nil || m.calls != 1 {
		t.Fatalf("省略头像应可修改资料：%v", err)
	}
	for _, id := range []int64{0, 9} {
		p.AvatarFileId = &id
		err := UpdateUserWithAvatar(ctx, s, 7, a, p)
		if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != xerr.SERVICE_UNAVAILABLE || m.calls != 1 {
			t.Fatalf("头像写入应在变更前拒绝：%v", err)
		}
	}
	err := UpdateUserWithAvatar(ctx, s, 7, nil, p)
	if ce, ok := xerr.AsCodeError(err); !ok || ce.GetErrCode() != xerr.PERMISSION_DENIED {
		t.Fatalf("缺少身份应拒绝：%v", err)
	}
}
