package aiservicelogic

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go-zero-admin/application/ai/rpc/internal/upstream"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSafeCallOutcome(t *testing.T) {
	for _, tc := range []struct {
		err         error
		state, code string
	}{
		{nil, "succeeded", ""},
		{context.DeadlineExceeded, "timeout", "deadline"},
		{status.Error(codes.DeadlineExceeded, "private"), "timeout", "deadline"},
		{status.Error(codes.Canceled, "private"), "cancelled", "cancelled"},
		{context.Canceled, "cancelled", "cancelled"},
		{upstream.ErrIncomplete, "unknown", "incomplete"},
		{upstream.ErrConfig, "failed", "connection"},
		{upstream.ErrInputs, "failed", "schema"},
		{upstream.ErrUnsupported, "failed", "schema"},
		{errors.New("private"), "failed", "upstream"},
	} {
		err := tc.err
		if err != nil {
			err = fmt.Errorf("包装错误 %w", err)
		}
		if state, code := outcome(err); state != tc.state || code != tc.code {
			t.Errorf("调用结算应为 %q %q", tc.state, tc.code)
		}
	}
}
