package file

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/file/rpc/client/fileservice"
	"go-zero-admin/application/file/rpc/filepb"
	"go-zero-admin/pkg/xerr"
)

type multipartCapture struct {
	fileservice.FileService
	grpc.ClientStream
	ctx               context.Context
	received          strings.Builder
	failSend          bool
	reject            error
	closed, finalized int
}

func (c *multipartCapture) UploadFileStream(ctx context.Context, _ ...grpc.CallOption) (filepb.FileService_UploadFileStreamClient, error) {
	c.ctx = ctx
	return c, nil
}

func (c *multipartCapture) Send(chunk *filepb.UploadFileChunk) error {
	if c.reject != nil {
		return io.EOF
	}
	if len(chunk.Content) > 0 && c.failSend {
		return errors.New("发送失败")
	}
	c.received.Write(chunk.Content)
	return nil
}

func (c *multipartCapture) RecvMsg(any) error { return c.reject }

func TestUploadEarlyRejection(t *testing.T) {
	capture := &multipartCapture{reject: xerr.NewErrCode(xerr.PERMISSION_DENIED).GRPCStatus().Err()}
	service := &svc.ServiceContext{FileRpc: capture, Validator: svc.NewValidator()}
	ctx := context.WithValue(t.Context(), middleware.CtxKeyUserID, int64(7))
	_, err := NewUploadMultipartLogic(ctx, service).UploadMultipart(&types.UploadMultipartReq{}, "test.txt", 4, strings.NewReader("data"))
	if !errors.Is(err, capture.reject) || capture.finalized != 0 || capture.closed != 0 || capture.ctx.Err() != context.Canceled {
		t.Fatal("服务端提前拒绝应保留 RPC 错误并取消上传，不能正常结束流")
	}
}

func (c *multipartCapture) CloseSend() error {
	c.closed++
	return nil
}

func (c *multipartCapture) CloseAndRecv() (*filepb.UploadFileResponse, error) {
	c.finalized++
	return &filepb.UploadFileResponse{File: &filepb.FileInfo{Id: 12}}, nil
}

func TestMultipartPublishesOnlyCompleteUpload(t *testing.T) {
	for _, tc := range []struct {
		name              string
		input             io.Reader
		failSend, success bool
	}{
		{"读取失败", io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(io.ErrUnexpectedEOF)), false, false},
		{"提前结束", strings.NewReader("abc"), false, false},
		{"长度超出", strings.NewReader("abcde"), false, false},
		{"发送失败", strings.NewReader("abcd"), true, false},
		{"完整发送", iotest.DataErrReader(strings.NewReader("abcd")), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := &multipartCapture{failSend: tc.failSend}
			service := &svc.ServiceContext{FileRpc: capture, Validator: svc.NewValidator()}
			service.Config.FileRpc = &zrpc.RpcClientConf{Timeout: 40000}
			ctx := context.WithValue(t.Context(), middleware.CtxKeyUserID, int64(7))
			result, err := NewUploadMultipartLogic(ctx, service).UploadMultipart(&types.UploadMultipartReq{}, "test.txt", 4, tc.input)
			if capture.ctx == nil || capture.ctx.Err() != context.Canceled || capture.closed != 0 {
				t.Fatal("退出时应取消子流，不能额外发送正常 EOF")
			}
			if deadline, ok := capture.ctx.Deadline(); !ok || time.Until(deadline) > 40*time.Second {
				t.Fatal("流式上传未应用 RPC 超时")
			}
			if tc.success {
				if err != nil || result == nil || capture.finalized != 1 || capture.received.String() != "abcd" {
					t.Fatalf("完整上传应仅发布一次 %v", err)
				}
			} else if err == nil || result != nil || capture.finalized != 0 {
				t.Fatal("异常上传不能发布文件")
			}
		})
	}
}
