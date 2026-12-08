package roleservicelogic

import (
	"context"
	"encoding/json"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
)

type cachedRoleReader struct {
	model.SysRoleModel
	payload string
}

func (r cachedRoleReader) FindOne(context.Context, uint64) (*model.SysRole, error) {
	var role model.SysRole
	err := json.Unmarshal([]byte(r.payload), &role)
	return &role, err
}
func (cachedRoleReader) ListMenuIdsByRole(context.Context, int64) ([]int64, error) { return nil, nil }
func (cachedRoleReader) CountUsersByRoleCodes(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}

type roleDetailViewer struct{ model.SysUserModel }

func (roleDetailViewer) FindScopedUser(context.Context, int64, model.UserActor) (*model.SysUser, error) {
	return &model.SysUser{Status: 1}, nil
}

func TestGetRoleScopeFromCachedRole(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		want          [3]string
	}{
		{"旧缓存", `{"Id":9,"DataScope":"DEPT"}`, [3]string{"INHERIT", "INHERIT", "INHERIT"}},
		{"当前缓存", `{"Id":9,"DataScope":"DEPT","ReadDataScope":"ALL","WriteDataScope":"SELF","ExportDataScope":"INHERIT"}`, [3]string{"ALL", "SELF", "INHERIT"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &svc.ServiceContext{SysRoleModel: cachedRoleReader{payload: tc.payload}, SysUserModel: roleDetailViewer{}}
			resp, err := NewGetRoleLogic(t.Context(), s).GetRole(&adminpb.GetRoleRequest{Actor: &adminpb.Actor{UserId: 1}, RoleId: 9})
			if err != nil {
				t.Fatal(err)
			}
			got := [3]string{resp.Role.ReadDataScope, resp.Role.WriteDataScope, resp.Role.ExportDataScope}
			if got != tc.want || resp.Role.DataScope != "DEPT" {
				t.Fatalf("基础范围 %s，按动作范围 %q，预期 %q", resp.Role.DataScope, got, tc.want)
			}
		})
	}
}
