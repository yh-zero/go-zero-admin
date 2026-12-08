package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	menuhandler "go-zero-admin/application/admin/api/internal/handler/menu"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/menuservice"
)

type menuContractRPC struct {
	menuservice.MenuService
	created *adminpb.CreateMenuRequest
	updated *adminpb.UpdateMenuRequest
	ids     []int64
}

func (c *menuContractRPC) CreateMenu(_ context.Context, in *adminpb.CreateMenuRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	c.created = in
	return &adminpb.NoDataResponse{}, nil
}

func (c *menuContractRPC) UpdateMenu(_ context.Context, in *adminpb.UpdateMenuRequest, _ ...grpc.CallOption) (*adminpb.NoDataResponse, error) {
	data, err := proto.Marshal(in)
	if err != nil {
		return nil, err
	}
	c.updated = &adminpb.UpdateMenuRequest{}
	return &adminpb.NoDataResponse{}, proto.Unmarshal(data, c.updated)
}

func (c *menuContractRPC) GetMenu(context.Context, *adminpb.GetMenuRequest, ...grpc.CallOption) (*adminpb.GetMenuResponse, error) {
	return &adminpb.GetMenuResponse{Menu: &adminpb.MenuInfo{Id: 7, ApiIds: c.ids}}, nil
}

func TestMenuMappingHTTPContract(t *testing.T) {
	installRouteResponseHandlers(t)
	rpc := &menuContractRPC{}
	s := &svc.ServiceContext{MenuRpc: rpc, Validator: svc.NewValidator()}
	request := func(handler http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler(rec, withRouteIdentity(pathvar.WithVars(req, map[string]string{"id": "7"})))
		return rec
	}
	rec := request(menuhandler.CreateMenuHandler(s), http.MethodPost, "/v1/sys/menu/create", `{"title":"菜单","type":2,"api_ids":[9]}`)
	assertJSONEnvelope(t, rec, 200)
	if !slices.Equal(rpc.created.GetApiIds(), []int64{9}) {
		t.Fatalf("创建丢失映射: %v", rpc.created)
	}
	for _, tc := range []struct {
		body    string
		ids     []int64
		present bool
	}{
		{`{"title":"新标题"}`, nil, false},
		{`{"api_ids":[]}`, nil, true},
		{`{"api_ids":[3,5]}`, []int64{3, 5}, true},
	} {
		rec = request(menuhandler.UpdateMenuHandler(s), http.MethodPut, "/v1/sys/menu/7", tc.body)
		assertJSONEnvelope(t, rec, 200)
		if rpc.updated.GetUpdateApiIds() != tc.present || !slices.Equal(rpc.updated.GetApiIds(), tc.ids) {
			t.Fatalf("更新 %s 经 RPC 传输后为 %v", tc.body, rpc.updated)
		}
	}
	rpc.updated = nil
	rec = request(menuhandler.UpdateMenuHandler(s), http.MethodPut, "/v1/sys/menu/7", `{"api_ids":[0]}`)
	assertJSONEnvelope(t, rec, 400)
	if rpc.updated != nil {
		t.Fatal("无效 API ID 仍调用了 RPC")
	}
	for _, ids := range [][]int64{nil, {9, 10}} {
		rpc.ids = ids
		rec = request(menuhandler.GetMenuHandler(s), http.MethodGet, "/v1/sys/menu/7", "")
		assertJSONEnvelope(t, rec, 200)
		var envelope struct {
			Result struct {
				Menu struct {
					APIIDs []int64 `json:"api_ids"`
				}
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Result.Menu.APIIDs == nil || !slices.Equal(envelope.Result.Menu.APIIDs, ids) {
			t.Fatalf("菜单详情缺少完整映射: %s", rec.Body.String())
		}
	}
}
