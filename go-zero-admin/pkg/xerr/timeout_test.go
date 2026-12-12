package xerr

import (
	"context"
	"fmt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"net/http"
	"testing"
)

func TestRequestInterruptionIsNotBadInput(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code uint32
	}{
		{fmt.Errorf("deadline: %w", context.DeadlineExceeded), REQUEST_TIMEOUT},
		{context.Canceled, REQUEST_CANCELED},
		{status.Error(codes.DeadlineExceeded, "deadline"), REQUEST_TIMEOUT},
		{status.Error(codes.Canceled, "cancel"), REQUEST_CANCELED},
		{fmt.Errorf("malformed"), REQUEST_PARAM_ERROR},
	} {
		code, v := Handler(t.Context(), tc.err)
		if code != http.StatusOK || v.(map[string]any)["code"] != tc.code {
			t.Fatalf("unexpected mapping %v: %d %v", tc.err, code, v)
		}
	}
}
