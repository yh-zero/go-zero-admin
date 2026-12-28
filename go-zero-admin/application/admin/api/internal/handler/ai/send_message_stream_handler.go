// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2
// 本入口响应为 SSE 流式（text/event-stream），不返回统一 JSON 信封；
// 开流前的校验、鉴权和请求登记错误返回统一 JSON 信封。

package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/rest/httpx"
	"go-zero-admin/application/admin/api/internal/logic/ai"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/pkg/xerr"
)

// sseHeartbeat 小于 nginx proxy_read_timeout(125s)，防止空闲流被代理掐断。
const sseHeartbeat = 15 * time.Second

func SendMessageStreamHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AiSendMessageReq
		if err := httpx.Parse(r, &req); err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		// go-zero 的 SSE 跳过普通 HTTP 超时，zrpc 的超时拦截器只覆盖一元调用。
		timeout := 120 * time.Second
		if cfg := svcCtx.Config.AiRpc; cfg != nil && cfg.Timeout > 0 {
			timeout = min(timeout, time.Duration(cfg.Timeout)*time.Millisecond)
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		l := ai.NewSendMessageStreamLogic(ctx, svcCtx)
		stream, err := l.SendMessageStream(&req)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}

		// 服务端流首次 Recv 才能确认 RPC 端是否拒绝鉴权或请求认领。
		first, err := stream.Recv()
		if _, _, rejected := xerr.FromGRPCError(err); rejected || xerr.IsRPCOverload(err) {
			httpx.ErrorCtx(ctx, w, err)
			return
		}
		if ctx.Err() != nil {
			httpx.ErrorCtx(ctx, w, ctx.Err())
			return
		}
		deadline, _ := ctx.Deadline()
		_ = http.NewResponseController(w).SetWriteDeadline(deadline)
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		state := streamState{req: &req}
		// 开流后 HTTP 状态已固定，审计以成功终帧是否送达为准。
		defer func() {
			if !state.delivered {
				middleware.MarkAuditError(ctx)
			}
		}()
		if terminal, err := state.writeChunk(w, first); err != nil || terminal {
			return
		}

		// 写入、Flush 失败或客户端断开时，取消 RPC 以释放阻塞的 Recv。
		recvCh := make(chan *aipb.StreamChunk)
		go func() {
			defer close(recvCh)
			for {
				chunk, err := stream.Recv()
				if err != nil || chunk == nil {
					return
				}
				select {
				case recvCh <- chunk:
				case <-ctx.Done():
					return
				}
				if chunk.Type == "done" || chunk.Type == "error" {
					return
				}
			}
		}()

		ticker := time.NewTicker(sseHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := writeSSEFrame(w, ": ping\n\n"); err != nil {
					return
				}
			case chunk := <-recvCh:
				if ctx.Err() != nil {
					return
				}
				terminal, err := state.writeChunk(w, chunk)
				if err != nil || terminal {
					return
				}
			}
		}
	}
}

type streamState struct {
	req       *types.AiSendMessageReq
	threadId  int64
	delivered bool
}

// 只允许当前请求的一组 meta、delta、done。没有终帧的 EOF 不能算成功。
func (s *streamState) writeChunk(w http.ResponseWriter, chunk *aipb.StreamChunk) (bool, error) {
	switch chunk.GetType() {
	case "meta":
		if s.threadId != 0 || chunk.ThreadId <= 0 || chunk.RequestId != s.req.RequestId ||
			(s.req.ThreadId != 0 && chunk.ThreadId != s.req.ThreadId) {
			break
		}
		s.threadId = chunk.ThreadId
		return false, writeSSEEvent(w, "meta", map[string]any{"request_id": chunk.RequestId, "thread_id": chunk.ThreadId})
	case "delta":
		if s.threadId != 0 {
			return false, writeSSEEvent(w, "delta", map[string]any{"text": chunk.Text})
		}
	case "done":
		m := chunk.Message
		if s.threadId != 0 && m != nil && m.Id > 0 && m.ThreadId == s.threadId && m.RequestId == s.req.RequestId &&
			m.Question == s.req.Question && m.Status == "succeeded" && strings.TrimSpace(m.Answer) != "" {
			err := writeSSEEvent(w, "done", map[string]any{"message": ai.MapMessage(m)})
			s.delivered = err == nil
			return true, err
		}
	case "error":
		if chunk.Text != "" {
			return true, writeSSEEvent(w, "error", map[string]any{"message": chunk.Text})
		}
	}
	return true, writeSSEEvent(w, "error", map[string]any{"message": "流式响应中断，请按原请求号查询结果"})
}

func writeSSEEvent(w http.ResponseWriter, event string, data map[string]any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return writeSSEFrame(w, "event: "+event+"\ndata: "+string(payload)+"\n\n")
}

func writeSSEFrame(w http.ResponseWriter, frame string) error {
	n, err := io.WriteString(w, frame)
	if err != nil {
		return err
	}
	if n != len(frame) {
		return io.ErrShortWrite
	}
	return flushSSE(w)
}

func flushSSE(w http.ResponseWriter) error {
	// go-zero 的透传 Flush 会吞掉底层错误，先穿透包装，保留可报告错误的 FlushError。
	for {
		if _, ok := w.(interface{ FlushError() error }); ok {
			break
		}
		unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		w = unwrapper.Unwrap()
	}
	return http.NewResponseController(w).Flush()
}
