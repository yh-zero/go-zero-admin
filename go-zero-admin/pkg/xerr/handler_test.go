package xerr

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/zeromicro/go-zero/core/breaker"
	"github.com/zeromicro/go-zero/core/load"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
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

func TestHandlerRPCOverload(t *testing.T) {
	withQuota, err := status.New(codes.ResourceExhausted, load.ErrServiceOverloaded.Error()).WithDetails(&errdetails.QuotaFailure{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		err        error
		httpStatus int
		code       uint32
	}{
		{"客户端熔断", fmt.Errorf("client: %w", breaker.ErrServiceUnavailable), http.StatusServiceUnavailable, SERVICE_UNAVAILABLE},
		{"本地降载", load.ErrServiceOverloaded, http.StatusServiceUnavailable, SERVICE_UNAVAILABLE},
		{"服务端熔断", status.Error(codes.Unavailable, breaker.ErrServiceUnavailable.Error()), http.StatusServiceUnavailable, SERVICE_UNAVAILABLE},
		{"服务端降载", fmt.Errorf("rpc: %w", status.Error(codes.ResourceExhausted, load.ErrServiceOverloaded.Error())), http.StatusServiceUnavailable, SERVICE_UNAVAILABLE},
		{"消息过大", status.Error(codes.ResourceExhausted, "received message larger than max"), http.StatusOK, SERVER_COMMON_ERROR},
		{"配额详情", withQuota.Err(), http.StatusOK, SERVER_COMMON_ERROR},
		{"状态不符", status.Error(codes.Unavailable, load.ErrServiceOverloaded.Error()), http.StatusOK, SERVER_COMMON_ERROR},
		{"仅文案相同", errors.New(breaker.ErrServiceUnavailable.Error()), http.StatusOK, REQUEST_PARAM_ERROR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, body := Handler(t.Context(), tc.err)
			if got != tc.httpStatus || codeOf(t, body) != tc.code || body.(map[string]any)["msg"] != MapErrMsg(tc.code) {
				t.Fatalf("错误响应不符: HTTP %d, %v", got, body)
			}
		})
	}
}

func TestHandlerDoesNotExposeRPCStatusText(t *testing.T) {
	for _, tc := range []struct {
		domain, code string
		want         uint32
	}{
		{"other", "403", REQUEST_TIMEOUT},
		{detailDomain, "invalid", REQUEST_TIMEOUT},
		{detailDomain, "403", PERMISSION_DENIED},
	} {
		st, err := status.New(codes.DeadlineExceeded, "internal").WithDetails(&errdetails.ErrorInfo{
			Domain: tc.domain, Reason: detailReason, Metadata: map[string]string{detailCodeKey: tc.code},
		})
		if err != nil {
			t.Fatal(err)
		}
		got, body := Handler(t.Context(), st.Err())
		if got != http.StatusOK || codeOf(t, body) != tc.want || body.(map[string]any)["msg"] != MapErrMsg(tc.want) {
			t.Fatalf("错误详情未安全映射: HTTP %d, %v", got, body)
		}
	}
}

func TestRPCStatusPreservesBusinessDetails(t *testing.T) {
	for _, tc := range []struct {
		code uint32
		want codes.Code
	}{
		{SERVER_COMMON_ERROR, codes.Internal},
		{DB_ERROR, codes.Internal},
		{REQUEST_TIMEOUT, codes.DeadlineExceeded},
		{REQUEST_CANCELED, codes.Canceled},
		{REQUEST_PARAM_ERROR, codes.Unknown},
		{PERMISSION_DENIED, codes.Unknown},
		{429, codes.Unknown},
		{SERVICE_UNAVAILABLE, codes.Unknown},
		{DB_UPDATE_AFFECTED_ZERO, codes.Unknown},
		{USER_NOT_FOUND, codes.Unknown},
	} {
		const msg = "业务提示"
		err := NewErrCodeMsg(tc.code, msg).GRPCStatus().Err()
		if got := status.Code(err); got != tc.want {
			t.Errorf("业务码 %d 的 gRPC 状态为 %v，预期 %v", tc.code, got, tc.want)
		}
		got, body := Handler(t.Context(), err)
		if got != http.StatusOK || codeOf(t, body) != tc.code || body.(map[string]any)["msg"] != msg {
			t.Errorf("业务码 %d 未保留原错误详情: HTTP %d, %v", tc.code, got, body)
		}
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
