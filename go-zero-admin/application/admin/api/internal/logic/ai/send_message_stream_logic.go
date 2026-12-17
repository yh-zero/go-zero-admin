package ai

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/pkg/xerr"
)

type SendMessageStreamLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSendMessageStreamLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SendMessageStreamLogic {
	return &SendMessageStreamLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

// SendMessageStream 校验并建立到 ai-rpc 的服务端流；帧编码与心跳由 handler 负责（协议处理留在 handler）。
func (l *SendMessageStreamLogic) SendMessageStream(req *types.AiSendMessageReq) (aipb.AiService_SendMessageStreamClient, error) {
	if strings.TrimSpace(req.Question) == "" || strings.ContainsRune(req.Question, 0) {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	actor, err := checkedActor(l.ctx, l.svcCtx, req)
	if err != nil {
		return nil, err
	}
	return l.svcCtx.AiRpc.SendMessageStream(l.ctx, &aipb.SendMessageRequest{
		Actor: actor, RequestId: req.RequestId, AppId: req.AppId, AppVersion: req.AppVersion, ThreadId: req.ThreadId, Question: req.Question, Inputs: req.Inputs,
	})
}
