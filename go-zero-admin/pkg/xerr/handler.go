package xerr

import (
	"context"
	"errors"
	"net/http"

	"github.com/zeromicro/go-zero/core/breaker"
	"github.com/zeromicro/go-zero/core/load"
	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// 精确匹配 zrpc 服务端拦截器返回的无详情状态，避免把消息过大、配额限制等当作降载。
var (
	errRPCBreakerOpen = status.Error(codes.Unavailable, breaker.ErrServiceUnavailable.Error())
	errRPCOverloaded  = status.Error(codes.ResourceExhausted, load.ErrServiceOverloaded.Error())
)

// IsRPCOverload 仅识别已知的熔断和降载，流式接口可在发送第一帧前复用。
func IsRPCOverload(err error) bool {
	return errors.Is(err, breaker.ErrServiceUnavailable) || errors.Is(err, load.ErrServiceOverloaded) ||
		errors.Is(err, errRPCBreakerOpen) || errors.Is(err, errRPCOverloaded)
}

// Success 由 go-zero 成功出口统一包装，业务 logic 不处理 HTTP 响应。
func Success(_ context.Context, data any) any {
	return map[string]any{"code": SUCCESS, "msg": MapErrMsg(SUCCESS), "result": data}
}

// Handler 常规业务错误保持 HTTP 200，本地服务不可用、RPC 熔断和降载使用 HTTP 503。
func Handler(ctx context.Context, err error) (int, interface{}) {
	// 1. 进程内业务错误
	if ce, ok := AsCodeError(err); ok {
		observeAPIError(ctx, err, ce.GetErrCode(), "logic")
		if ce.GetErrCode() == SERVICE_UNAVAILABLE {
			return http.StatusServiceUnavailable, map[string]any{"code": ce.GetErrCode(), "msg": ce.GetErrMsg()}
		}
		return http.StatusOK, map[string]interface{}{"code": ce.GetErrCode(), "msg": ce.GetErrMsg()}
	}
	// 2. RPC 业务详情优先于通用状态码，保留调用方的业务提示。
	st, isRPC := status.FromError(err)
	if isRPC && st != nil {
		if code, msg, found := fromGRPCStatus(st); found {
			observeAPIError(ctx, err, code, "rpc")
			return http.StatusOK, map[string]any{"code": code, "msg": msg}
		}
	}
	if IsRPCOverload(err) {
		observeAPIError(ctx, err, SERVICE_UNAVAILABLE, "rpc_transport")
		return http.StatusServiceUnavailable, map[string]any{"code": uint32(SERVICE_UNAVAILABLE), "msg": MapErrMsg(SERVICE_UNAVAILABLE)}
	}
	// 超时或取消不代表业务已回滚，避免误报为参数错误并引导重复提交。
	var interrupted uint32
	switch {
	case errors.Is(err, context.DeadlineExceeded) || st.Code() == codes.DeadlineExceeded:
		interrupted = REQUEST_TIMEOUT
	case errors.Is(err, context.Canceled) || st.Code() == codes.Canceled:
		interrupted = REQUEST_CANCELED
	}
	if interrupted != 0 {
		observeAPIError(ctx, err, interrupted, "timeout_or_cancel")
		return http.StatusOK, map[string]any{"code": interrupted, "msg": MapErrMsg(interrupted)}
	}
	if isRPC {
		observeAPIError(ctx, err, SERVER_COMMON_ERROR, "rpc_transport")
		// 传输错误只返回通用提示，避免暴露内部地址和底层错误细节。
		return http.StatusOK, map[string]interface{}{"code": uint32(SERVER_COMMON_ERROR), "msg": MapErrMsg(SERVER_COMMON_ERROR)}
	}
	// 3. 参数解析等框架错误：同样走信封，不再返回裸 HTTP 400
	observeAPIError(ctx, err, REQUEST_PARAM_ERROR, "framework")
	return http.StatusOK, map[string]interface{}{"code": uint32(REQUEST_PARAM_ERROR), "msg": MapErrMsg(REQUEST_PARAM_ERROR)}
}

// Unauthorized JWT 失败回调
func Unauthorized(w http.ResponseWriter, r *http.Request, err error) {
	httpx.ErrorCtx(r.Context(), w, NewErrCode(TOKEN_EXPIRE_ERROR))
}
