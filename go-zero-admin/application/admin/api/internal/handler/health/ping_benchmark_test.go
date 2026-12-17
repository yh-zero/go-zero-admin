package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest/httpx"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/pkg/xerr"
	"go-zero-admin/test/benchutil"
)

// 测量本机 HTTP 往返、真实 handler 和响应信封。不启动服务，也不接入平台中间件。
func BenchmarkAdminHTTPPing(b *testing.B) {
	httpx.SetOkHandler(xerr.Success)
	defer httpx.SetOkHandler(nil)
	server := httptest.NewServer(PingHandler(&svc.ServiceContext{Validator: svc.NewValidator()}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	benchutil.Measure(b, func() {
		resp, err := client.Get(server.URL + "/ping")
		if err != nil {
			b.Fatal(err)
		}
		defer resp.Body.Close()
		var envelope struct {
			Code   int
			Result struct{ Msg string }
		}
		if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil || resp.StatusCode != http.StatusOK ||
			envelope.Code != 200 || envelope.Result.Msg != "pong" {
			b.Fatalf("ping 响应异常，HTTP %d，业务码 %d，错误 %v", resp.StatusCode, envelope.Code, err)
		}
	})
}
