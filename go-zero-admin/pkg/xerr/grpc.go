package xerr

import (
	"strconv"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// 错误详情在 details 中的 key
const (
	detailDomain  = "go-zero-admin"
	detailReason  = "BUSINESS_ERROR"
	detailCodeKey = "code"
	detailMsgKey  = "msg"
)

// GRPCStatus 实现 gRPC status 接口，使 CodeError 能携带业务码跨服务传递
func (e *CodeError) GRPCStatus() *status.Status {
	// zrpc 按状态码统计熔断失败。业务拒绝（含功能未启用的 503）不计入故障。
	code := codes.Unknown
	switch e.errCode {
	case SERVER_COMMON_ERROR, DB_ERROR:
		code = codes.Internal
	case REQUEST_TIMEOUT:
		code = codes.DeadlineExceeded
	case REQUEST_CANCELED:
		code = codes.Canceled
	}
	s, _ := status.New(code, e.errMsg).WithDetails(&errdetails.ErrorInfo{
		Reason: detailReason,
		Domain: detailDomain,
		Metadata: map[string]string{
			detailCodeKey: strconv.FormatUint(uint64(e.errCode), 10),
			detailMsgKey:  e.errMsg,
		},
	})
	return s
}

// FromGRPCError 从 gRPC error 中还原业务错误码（API 侧调用）
func FromGRPCError(err error) (uint32, string, bool) {
	st, ok := status.FromError(err)
	if !ok || st == nil {
		return 0, "", false
	}
	return fromGRPCStatus(st)
}

func fromGRPCStatus(st *status.Status) (uint32, string, bool) {
	for _, d := range st.Details() {
		det, ok := d.(*errdetails.ErrorInfo)
		if !ok || det.Domain != detailDomain || det.Reason != detailReason {
			continue
		}
		code, err := strconv.ParseUint(det.Metadata[detailCodeKey], 10, 32)
		if err != nil || code == 0 {
			continue
		}
		msg := det.Metadata[detailMsgKey]
		if msg == "" {
			// 包装后的状态文本可能包含内部调用信息。
			msg = MapErrMsg(uint32(code))
		}
		return uint32(code), msg, true
	}
	return 0, st.Message(), false
}
