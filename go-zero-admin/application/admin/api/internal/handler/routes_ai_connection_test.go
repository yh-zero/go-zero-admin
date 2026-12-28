package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/client/aiservice"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/grpc"
)

type connectionRouteClient struct {
	aiservice.AiService
	req *aipb.SaveConnectionRequest
}

func (c *connectionRouteClient) SaveConnection(_ context.Context, req *aipb.SaveConnectionRequest, _ ...grpc.CallOption) (*aipb.EmptyResponse, error) {
	c.req = req
	return &aipb.EmptyResponse{}, nil
}

func TestRegisteredAICreateConnection(t *testing.T) {
	installRouteResponseHandlers(t)
	client := &connectionRouteClient{}
	route := registeredAIRoute(t, client, http.MethodPost, "/v1/sys/ai/connections")
	key := uuid.NewString()
	for _, tc := range []struct {
		name, fields string
		code         uint32
		testOnly     bool
	}{
		{"只读测试", `"name":"","enabled":false,"test_only":true`, xerr.SUCCESS, true},
		{"沿用创建", `"name":"demo","enabled":true`, xerr.SUCCESS, false},
		{"显式创建", `"name":"demo","enabled":true,"test_only":false`, xerr.SUCCESS, false},
		{"创建必须有名称", `"name":"","enabled":false`, xerr.REQUEST_PARAM_ERROR, false},
		{"测试不能附带名称", `"name":"demo","enabled":false,"test_only":true`, xerr.REQUEST_PARAM_ERROR, false},
		{"测试不能启用", `"name":"","enabled":true,"test_only":true`, xerr.REQUEST_PARAM_ERROR, false},
		{"缺少名称", `"enabled":false,"test_only":true`, xerr.REQUEST_PARAM_ERROR, false},
		{"缺少启停状态", `"name":"","test_only":true`, xerr.REQUEST_PARAM_ERROR, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client.req = nil
			body := fmt.Sprintf(`{"platform":"dify","protocol":"dify","base_url":"https://ai.example.test/v1","api_key":%q,%s}`, key, tc.fields)
			req := httptest.NewRequest(route.Method, route.Path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			route.Handler(rec, withRouteIdentity(req))
			if strings.Contains(rec.Body.String(), key) {
				t.Fatal("响应中包含密钥")
			}
			assertJSONEnvelope(t, rec, tc.code)
			if tc.code != xerr.SUCCESS {
				if client.req != nil {
					t.Fatal("无效的测试或创建参数不应进入 RPC")
				}
				return
			}
			var result struct{ Result json.RawMessage }
			if json.Unmarshal(rec.Body.Bytes(), &result) != nil || string(result.Result) != "{}" {
				t.Fatal("测试和创建应返回空结果")
			}
			got := client.req
			if got == nil || got.Actor.GetUserId() != 7 || got.Id != 0 || got.Version != 0 ||
				got.Platform != "dify" || got.Protocol != "dify" || got.ApiKey != key || got.BaseUrl != "https://ai.example.test/v1" ||
				got.TestOnly != tc.testOnly || got.Enabled == tc.testOnly || (got.Name == "") != tc.testOnly {
				t.Fatal("连接测试或创建参数未按契约传递")
			}
		})
	}
}
