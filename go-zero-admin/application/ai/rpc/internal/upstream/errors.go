package upstream

import (
	"context"
	"errors"
	"net/http"
)

// 只保留本地定义的错误分类，不携带响应原文、请求地址或凭据。
type upstreamError string

const (
	errAuth       upstreamError = "auth"
	errRateLimit  upstreamError = "rate_limit"
	errNotFound   upstreamError = "not_found"
	errSchema     upstreamError = "schema"
	errProtocol   upstreamError = "protocol"
	errConnection upstreamError = "connection"
	errDeadline   upstreamError = "deadline"
)

func (e upstreamError) Error() string { return ErrUpstream.Error() + " (" + string(e) + ")" }
func (e upstreamError) Unwrap() error { return ErrUpstream }

func statusError(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errAuth
	case http.StatusTooManyRequests:
		return errRateLimit
	case http.StatusNotFound:
		return errNotFound
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return errSchema
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return errDeadline
	default:
		return ErrUpstream
	}
}

// ErrorCode 用于诊断和调用记录，未知错误也只返回固定分类。
func ErrorCode(err error) string {
	var upstream upstreamError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, ErrIncomplete):
		return "incomplete"
	case errors.Is(err, ErrConfig):
		return "connection"
	case errors.Is(err, ErrUnsupported), errors.Is(err, ErrInputs):
		return "schema"
	case errors.As(err, &upstream):
		return string(upstream)
	default:
		return "upstream"
	}
}
