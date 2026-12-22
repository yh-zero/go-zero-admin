package file

import (
	"context"
	"io"
	"time"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/file/rpc/filepb"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

type UploadMultipartLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUploadMultipartLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UploadMultipartLogic {
	return &UploadMultipartLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

func (l *UploadMultipartLogic) UploadMultipart(req *types.UploadMultipartReq, fileName string, size int64, content io.Reader) (*types.UploadFileResp, error) {
	if err := l.svcCtx.Validator.StructCtx(l.ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	userId, err := fileUserID(l.ctx, l.svcCtx)
	if err != nil {
		return nil, err
	}
	username, _ := l.ctx.Value(middleware.CtxKeyUsername).(string)
	deptId, _ := l.ctx.Value(middleware.CtxKeyDeptId).(int64)
	ip, _ := l.ctx.Value(middleware.CtxKeyClientIP).(string)
	userAgent, _ := l.ctx.Value(middleware.CtxKeyUserAgent).(string)
	// go-zero 的客户端超时拦截器只作用于一元调用。流式上传也沿用 FileRpc 预算。
	var ctx context.Context
	var cancel context.CancelFunc
	if cfg := l.svcCtx.Config.FileRpc; cfg != nil && cfg.Timeout > 0 {
		ctx, cancel = context.WithTimeout(l.ctx, time.Duration(cfg.Timeout)*time.Millisecond)
	} else {
		ctx, cancel = context.WithCancel(l.ctx)
	}
	// 服务端把正常 EOF 当成发布信号，读取或发送失败时只能取消流。
	defer cancel()
	stream, err := l.svcCtx.FileRpc.UploadFileStream(ctx)
	if err != nil {
		return nil, err
	}
	if err = stream.Send(&filepb.UploadFileChunk{
		Actor:        &filepb.Actor{UserID: userId, Username: username, DeptId: deptId, IP: ip, UserAgent: userAgent},
		OriginalName: fileName, Scene: req.Scene, Visibility: req.Visibility,
	}); err != nil {
		return nil, uploadSendError(stream, err)
	}
	buffer := make([]byte, 256<<10)
	var sent int64
	for {
		n, readErr := content.Read(buffer)
		if readErr != nil && readErr != io.EOF {
			return nil, readErr
		}
		sent += int64(n)
		if sent > size || (readErr == io.EOF && sent != size) {
			return nil, xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, "上传文件大小与表单不符")
		}
		if n > 0 {
			if err = stream.Send(&filepb.UploadFileChunk{Content: buffer[:n]}); err != nil {
				return nil, uploadSendError(stream, err)
			}
		}
		if readErr == io.EOF {
			break
		}
	}
	response, err := stream.CloseAndRecv()
	if err != nil {
		return nil, err
	}
	return &types.UploadFileResp{File: mapFileInfo(response.File)}, nil
}

// 服务端提前拒绝时 Send 可能只返回 EOF。只读最终状态，不能通过 CloseAndRecv 发布残缺文件。
func uploadSendError(stream filepb.FileService_UploadFileStreamClient, err error) error {
	if err != io.EOF {
		return err
	}
	if statusErr := stream.RecvMsg(&filepb.UploadFileResponse{}); statusErr != nil && statusErr != io.EOF {
		return statusErr
	}
	return xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
}
