package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	rolehandler "go-zero-admin/application/admin/api/internal/handler/role"
	userhandler "go-zero-admin/application/admin/api/internal/handler/user"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/roleservice"
	"go-zero-admin/application/admin/rpc/client/userservice"
)

type scopeContractRoles struct {
	roleservice.RoleService
	update *adminpb.UpdateRoleRequest
}

func (c *scopeContractRoles) UpdateRole(_ context.Context, in *adminpb.UpdateRoleRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	c.update = in
	return &adminpb.NoDataResponse{}, nil
}

func (*scopeContractRoles) GetRole(_ context.Context, in *adminpb.GetRoleRequest, _ ...grpc.CallOption) (*adminpb.GetRoleResponse, error) {
	resp := &adminpb.GetRoleResponse{Role: &adminpb.RoleInfo{Id: in.RoleId, ReadDataScope: "DEPT", WriteDataScope: "SELF", ExportDataScope: "INHERIT"}}
	if in.IncludeMenuImpact {
		resp.MenuImpact = &adminpb.RoleMenuImpact{Snapshot: strings.Repeat("b", 64)}
	}
	return resp, nil
}

func (*scopeContractRoles) GetRoleList(context.Context, *adminpb.GetRoleListRequest, ...grpc.CallOption) (*adminpb.GetRoleListResponse, error) {
	return &adminpb.GetRoleListResponse{List: []*adminpb.RoleInfo{{Id: 19}, {Id: 20, MenuIds: []int64{7}}},
		Page: &adminpb.PageResponse{Total: 2}}, nil
}

func TestUpdateRoleHTTPOriginalScopeValues(t *testing.T) {
	installRouteResponseHandlers(t)
	for _, tc := range []struct {
		name, body string
		want       *adminpb.UpdateRoleRequest
	}{
		{"仅说明", `{"description":"新说明"}`, &adminpb.UpdateRoleRequest{Description: proto.String("新说明")}},
		{"修改一个范围", `{"write_data_scope":"SELF","expected_scope_values":{"write_data_scope":"DEPT"}}`,
			&adminpb.UpdateRoleRequest{WriteDataScope: proto.String("SELF"), ExpectedScopeValues: &adminpb.RoleScopeValues{WriteDataScope: "DEPT"}}},
		{"多个范围分别取原值", `{"data_scope":"DEPT","read_data_scope":"SELF","export_data_scope":"INHERIT","expected_scope_values":{"data_scope":"ALL","read_data_scope":"DEPT_AND_CHILDREN","export_data_scope":"SELF"}}`,
			&adminpb.UpdateRoleRequest{DataScope: proto.String("DEPT"), ReadDataScope: proto.String("SELF"), ExportDataScope: proto.String("INHERIT"),
				ExpectedScopeValues: &adminpb.RoleScopeValues{DataScope: "ALL", ReadDataScope: "DEPT_AND_CHILDREN", ExportDataScope: "SELF"}}},
		{"旧客户端同值回传交由事务比较", `{"write_data_scope":"DEPT"}`, &adminpb.UpdateRoleRequest{WriteDataScope: proto.String("DEPT")}},
		{"原值枚举错误", `{"write_data_scope":"SELF","expected_scope_values":{"write_data_scope":"invalid"}}`, nil},
		{"原值对象类型错误", `{"write_data_scope":"SELF","expected_scope_values":"DEPT"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roles := &scopeContractRoles{}
			s := &svc.ServiceContext{RoleRpc: roles, Validator: svc.NewValidator()}
			req := httptest.NewRequest(http.MethodPut, "/v1/sys/role/19", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			rolehandler.UpdateRoleHandler(s)(rec, withRouteIdentity(pathvar.WithVars(req, map[string]string{"id": "19"})))
			if tc.want == nil {
				assertJSONEnvelope(t, rec, 400)
				if roles.update != nil {
					t.Fatal("参数无效时仍调用了 RPC")
				}
				return
			}
			assertJSONEnvelope(t, rec, 200)
			tc.want.RoleId = 19
			tc.want.Actor = &adminpb.Actor{UserId: 7}
			if !proto.Equal(roles.update, tc.want) {
				t.Fatalf("RPC 收到 %v，预期 %v", roles.update, tc.want)
			}
		})
	}
}

type scopeContractUsers struct {
	userservice.UserService
	user *adminpb.UserInfo
}

func (c *scopeContractUsers) GetUser(context.Context, *adminpb.GetUserRequest, ...grpc.CallOption) (*adminpb.GetUserResponse, error) {
	return &adminpb.GetUserResponse{User: c.user}, nil
}

func (c *scopeContractUsers) GetUserList(context.Context, *adminpb.GetUserListRequest, ...grpc.CallOption) (*adminpb.GetUserListResponse, error) {
	return &adminpb.GetUserListResponse{List: []*adminpb.UserInfo{c.user}, Page: &adminpb.PageResponse{Total: 1}}, nil
}

func TestRoleAndUserHTTPResponseShapes(t *testing.T) {
	installRouteResponseHandlers(t)
	version := strings.Repeat("a", 64)
	s := &svc.ServiceContext{RoleRpc: &scopeContractRoles{}, UserRpc: &scopeContractUsers{user: &adminpb.UserInfo{
		Id: 19, Username: "scope_fixture", RoleBindingsVersion: version,
	}}, Validator: svc.NewValidator()}
	read := func(path string, serve http.HandlerFunc) map[string]json.RawMessage {
		t.Helper()
		req := withRouteIdentity(httptest.NewRequest(http.MethodGet, path, nil))
		rec := httptest.NewRecorder()
		serve(rec, pathvar.WithVars(req, map[string]string{"id": "19"}))
		assertJSONEnvelope(t, rec, 200)
		var body struct{ Result map[string]json.RawMessage }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Result
	}
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(read("/v1/sys/user/list", userhandler.GetUserListHandler(s))["list"], &list); err != nil || len(list) != 1 {
		t.Fatalf("用户列表格式错误: %v", err)
	}
	var detail map[string]json.RawMessage
	if err := json.Unmarshal(read("/v1/sys/user/19", userhandler.GetUserHandler(s))["user"], &detail); err != nil {
		t.Fatal(err)
	}
	if list[0]["role_bindings_version"] != nil || string(detail["role_bindings_version"]) != `"`+version+`"` ||
		string(list[0]["role_ids"]) != "[]" || string(detail["role_ids"]) != "[]" || string(detail["username"]) != `"scope_fixture"` {
		t.Fatalf("用户概要或详情未遵守绑定契约: %s / %s", list[0], detail)
	}
	var roles []map[string]json.RawMessage
	if err := json.Unmarshal(read("/v1/sys/role/list", rolehandler.GetRoleListHandler(s))["list"], &roles); err != nil ||
		len(roles) != 2 || string(roles[0]["menu_ids"]) != "[]" || string(roles[1]["menu_ids"]) != "[7]" {
		t.Fatalf("角色列表菜单集合格式错误: %s，%v", roles, err)
	}
	for _, preview := range []bool{false, true} {
		path := "/v1/sys/role/19"
		if preview {
			path += "?include_menu_impact=true"
		}
		result := read(path, rolehandler.GetRoleHandler(s))
		var role map[string]json.RawMessage
		if err := json.Unmarshal(result["role"], &role); err != nil {
			t.Fatal(err)
		}
		if string(role["menu_ids"]) != "[]" || string(role["read_data_scope"]) != `"DEPT"` ||
			string(role["write_data_scope"]) != `"SELF"` || string(role["export_data_scope"]) != `"INHERIT"` ||
			(result["menu_impact"] != nil) != preview {
			t.Fatalf("角色详情格式错误，预览=%t: %s", preview, result)
		}
		if preview {
			var impact map[string]json.RawMessage
			if err := json.Unmarshal(result["menu_impact"], &impact); err != nil || string(impact["departments"]) != "[]" ||
				string(impact["snapshot"]) != `"`+strings.Repeat("b", 64)+`"` {
				t.Fatalf("空部门影响或快照格式错误: %s", result["menu_impact"])
			}
		}
	}
}
