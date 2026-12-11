package xerr

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func codeOf(t *testing.T, body interface{}) uint32 {
	t.Helper()
	m, ok := body.(map[string]any)
	if !ok {
		t.Fatalf("响应体类型不符: %T", body)
	}
	code, ok := m["code"].(uint32)
	if !ok {
		t.Fatalf("code 字段类型不符: %T", m["code"])
	}
	return code
}

func TestHandlerInProcessBusinessError(t *testing.T) {
	got, body := Handler(context.Background(), NewErrCode(PERMISSION_DENIED))
	if got != http.StatusOK {
		t.Fatalf("业务错误应保持 HTTP 200，实际 %d", got)
	}
	if code := codeOf(t, body); code != PERMISSION_DENIED {
		t.Fatalf("业务码应为 %d，实际 %d", PERMISSION_DENIED, code)
	}
}

func TestHandlerServiceUnavailable(t *testing.T) {
	got, body := Handler(context.Background(), NewErrCode(SERVICE_UNAVAILABLE))
	if got != http.StatusServiceUnavailable {
		t.Fatalf("就绪失败应为 HTTP 503，实际 %d", got)
	}
	if code := codeOf(t, body); code != SERVICE_UNAVAILABLE {
		t.Fatalf("业务码应为 %d，实际 %d", SERVICE_UNAVAILABLE, code)
	}
}

func TestHandlerRPCBusinessError(t *testing.T) {
	err := NewErrCode(USER_NOT_FOUND).GRPCStatus().Err()
	got, body := Handler(context.Background(), err)
	if got != http.StatusOK {
		t.Fatalf("RPC 业务错误应保持 HTTP 200，实际 %d", got)
	}
	if code := codeOf(t, body); code != USER_NOT_FOUND {
		t.Fatalf("应从 status details 还原业务码 %d，实际 %d", USER_NOT_FOUND, code)
	}
}

func TestHandlerRPCTransportError(t *testing.T) {
	err := status.Error(codes.Unavailable, "connection refused")
	got, body := Handler(context.Background(), err)
	if got != http.StatusOK {
		t.Fatalf("传输错误应走统一信封，实际 %d", got)
	}
	if code := codeOf(t, body); code != SERVER_COMMON_ERROR {
		t.Fatalf("传输错误应返回通用码 %d，实际 %d", SERVER_COMMON_ERROR, code)
	}
}

func TestHandlerFrameworkError(t *testing.T) {
	got, body := Handler(context.Background(), errors.New("parse failed"))
	if got != http.StatusOK {
		t.Fatalf("框架错误应走统一信封，实际 %d", got)
	}
	if code := codeOf(t, body); code != REQUEST_PARAM_ERROR {
		t.Fatalf("框架错误应返回参数错误码 %d，实际 %d", REQUEST_PARAM_ERROR, code)
	}
}
