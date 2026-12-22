package aiservicelogic

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"go-zero-admin/application/ai/rpc/internal/upstream"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// 固定作用域的不透明标识，不向外部系统发送用户名或邮箱。
func upstreamUser(instance string, user, dept, app int64) string {
	// 未设置实例标识的旧平台保留原会话身份。新租户由模板注入唯一实例 ID。
	key := fmt.Appendf(nil, "ai:%d:%d:%d", user, dept, app)
	if instance != "" {
		key = fmt.Appendf(key, ":%s", instance)
	}
	return fmt.Sprintf("%x", sha256.Sum256(key))
}

func encodeSources(sources []upstream.Source) string {
	if len(sources) == 0 {
		return "[]"
	}
	// 来源只有两个字符串字段，不含无法编码的动态值。
	data, _ := json.Marshal(sources)
	return string(data)
}

func outcome(err error) (string, string) {
	switch status.Code(err) {
	case codes.DeadlineExceeded:
		err = context.DeadlineExceeded
	case codes.Canceled:
		err = context.Canceled
	}
	code := upstream.ErrorCode(err)
	switch code {
	case "":
		return "succeeded", ""
	case "deadline":
		return "timeout", code
	case "cancelled":
		return "cancelled", code
	case "incomplete":
		return "unknown", code
	default:
		return "failed", code
	}
}
