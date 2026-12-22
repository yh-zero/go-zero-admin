package aiservicelogic

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/application/ai/rpc/internal/upstream"
)

type SendMessageStreamLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewSendMessageStreamLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SendMessageStreamLogic {
	return &SendMessageStreamLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *SendMessageStreamLogic) SendMessageStream(in *aipb.SendMessageRequest, stream aipb.AiService_SendMessageStreamServer) error {
	received := time.Now()
	scope, err := authorize(l.ctx, l.svcCtx, in.Actor, "POST", "/messages/stream")
	if err != nil {
		return err
	}
	if len(in.RequestId) != 36 || uuid.Validate(in.RequestId) != nil || in.AppId < 1 || in.ThreadId < 0 || !validText(in.Question, 16000) || strings.TrimSpace(in.Question) == "" {
		return invalid()
	}
	var input upstream.Input
	if in.AppVersion < 0 {
		return invalid()
	}
	sent := false
	if limiter := l.svcCtx.Limiter; limiter != nil {
		if err := l.svcCtx.Store.CheckTarget(l.ctx, scope, in.AppId, in.AppVersion); err != nil {
			return storeError(l.ctx, err)
		}
		release, err := limiter.Acquire(l.ctx, scope.UserId, in.AppId)
		if err != nil {
			return err
		}
		defer func() { release(sent) }()
	}
	var conn svc.Connection
	var identity string
	if l.svcCtx.InstanceId != "" {
		identity = upstreamUser(l.svcCtx.InstanceId, scope.UserId, scope.DeptId, in.AppId)
	}
	r, err := l.svcCtx.Store.Reserve(l.ctx, scope, in.AppId, in.ThreadId, in.RequestId, in.Question, identity, func(a model.BoundApp) error {
		if in.AppVersion > 0 && a.Version != in.AppVersion {
			return model.ErrConflict
		}
		var err error
		if a.ConnectionId == 0 {
			conn = l.svcCtx.Connections[a.ConnectionName]
		} else {
			conn, err = l.svcCtx.Client(model.AiConnection{Id: a.ConnectionId, Version: a.ConnectionVersion, Name: a.ConnectionName, Platform: a.Platform, BaseUrl: a.BaseUrl, Protocol: a.Protocol, ApiKeyEncrypted: a.ApiKeyEncrypted, Enabled: 1})
			if err != nil {
				return err
			}
		}
		if !validApp(a.AiApp, conn) {
			return upstream.ErrConfig
		}
		input, err = prepareInput(a.AiApp, in)
		return err
	})
	if err != nil {
		return storeError(l.ctx, err)
	}
	started := time.Now()
	call := r.Call
	aiInflight.Inc()
	saved := false
	defer func() { recordCall(received, call, saved) }()
	var result upstream.Result
	err = stream.Send(&aipb.StreamChunk{Type: "meta", RequestId: call.RequestId, ThreadId: call.ThreadId})
	if err == nil {
		err = l.ctx.Err()
	}
	if err == nil {
		input.User = r.Thread.UpstreamUser
		if input.User == "" {
			input.User = upstreamUser("", scope.UserId, scope.DeptId, r.App.Id)
		}
		input.SessionId = r.Thread.SessionId
		sent = true
		first := true
		result, err = conn.Client.Run(l.ctx, upstream.App{Kind: r.App.Kind, ExternalId: r.App.ExternalId}, input, func(text string) error {
			err := stream.Send(&aipb.StreamChunk{Type: "delta", Text: text})
			if err == nil && first && text != "" {
				aiDuration.Observe(time.Since(received).Milliseconds(), "first")
				first = false
			}
			return err
		})
	}
	call.LatencyMs = time.Since(started).Milliseconds()
	call.Status, call.ErrorCode = outcome(err)
	if result.Tokens != nil {
		call.Tokens.Valid = true
		call.Tokens.Int64 = *result.Tokens
	}
	if err == nil {
		call.Answer = result.Answer
		call.Sources = encodeSources(result.Sources)
	}
	// 浏览器断开后仍需在短时限内结算已发出的调用，不能用已取消的流上下文写库。
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 4*time.Second)
	defer cancel()
	if saveErr := l.svcCtx.Store.Finish(finishCtx, call, result.SessionId); saveErr != nil {
		return storeError(finishCtx, saveErr)
	}
	saved = true
	if err != nil {
		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
		return stream.Send(&aipb.StreamChunk{Type: "error", Text: "AI 应用未能完成请求，请查看调用记录"})
	}
	m, err := message(call)
	if err != nil {
		return storeError(l.ctx, err)
	}
	return stream.Send(&aipb.StreamChunk{Type: "done", Message: m})
}
