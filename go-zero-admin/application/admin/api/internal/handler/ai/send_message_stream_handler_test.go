package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	zerohandler "github.com/zeromicro/go-zero/rest/handler"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/zrpc"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/client/aiservice"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/grpc"
)

func TestWriteSSEEventFlushesImmediately(t *testing.T) {
	recorder := httptest.NewRecorder()
	if err := writeSSEEvent(recorder, "delta", map[string]any{"text": "内容\n\"引用\""}); err != nil {
		t.Fatal(err)
	}
	if !recorder.Flushed {
		t.Fatal("事件写入后必须立即 Flush")
	}
	if want := "event: delta\ndata: {\"text\":\"内容\\n\\\"引用\\\"\"}\n\n"; recorder.Body.String() != want {
		t.Fatalf("事件编码 = %q，预期 %q", recorder.Body.String(), want)
	}
}

func TestWriteSSEEventEncodingFailureDoesNotWrite(t *testing.T) {
	recorder := httptest.NewRecorder()
	err := writeSSEEvent(recorder, "delta", map[string]any{"text": make(chan string)})
	var unsupported *json.UnsupportedTypeError
	if !errors.As(err, &unsupported) {
		t.Fatalf("编码错误 = %v，预期不支持的 JSON 类型", err)
	}
	if recorder.Body.Len() != 0 || recorder.Flushed {
		t.Fatal("编码失败不能写入或 Flush 不完整事件")
	}
}

func TestWriteSSEFrameWriteFailuresDoNotFlush(t *testing.T) {
	writeErr := errors.New("写入失败")
	for _, test := range []struct {
		name  string
		short bool
		err   error
		want  error
	}{
		{name: "write_error", err: writeErr, want: writeErr},
		{name: "short_write", short: true, want: io.ErrShortWrite},
		{name: "short_write_with_error", short: true, err: writeErr, want: writeErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			writer := &sseWriteFailureWriter{ResponseWriter: httptest.NewRecorder(), short: test.short, err: test.err}
			if err := writeSSEFrame(writer, ": ping\n\n"); !errors.Is(err, test.want) {
				t.Fatalf("写帧错误 = %v，预期 %v", err, test.want)
			}
			if writer.flushCalls != 0 {
				t.Fatal("写入失败不能继续 Flush")
			}
		})
	}
}

func TestWriteSSEEventReturnsFlushError(t *testing.T) {
	flushErr := errors.New("Flush 失败")
	recorder := httptest.NewRecorder()
	writer := &sseFlushErrorWriter{ResponseWriter: recorder, err: flushErr}
	if err := writeSSEEvent(writer, "delta", map[string]any{"text": "内容"}); !errors.Is(err, flushErr) {
		t.Fatalf("事件错误 = %v，预期 %v", err, flushErr)
	}
	if want := "event: delta\ndata: {\"text\":\"内容\"}\n\n"; recorder.Body.String() != want {
		t.Fatalf("Flush 前事件内容 = %q，预期 %q", recorder.Body.String(), want)
	}
}

func TestWriteSSEEventReturnsFlushErrorThroughTrace(t *testing.T) {
	flushErr := errors.New("底层 Flush 失败")
	recorder := httptest.NewRecorder()
	writer := &sseFlushErrorWriter{ResponseWriter: recorder, err: flushErr}
	var eventErr error
	var written int
	handler := zerohandler.TraceHandler("sse-test", "/stream")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		countingWriter := &sseCountingWriter{ResponseWriter: w}
		eventErr = writeSSEEvent(countingWriter, "delta", map[string]any{"text": "内容"})
		written = countingWriter.written
	}))
	handler.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/stream", nil))
	if !errors.Is(eventErr, flushErr) {
		t.Fatalf("经 TraceHandler 包装后的事件错误 = %v，预期 %v", eventErr, flushErr)
	}
	if written != recorder.Body.Len() || written == 0 {
		t.Fatal("写入必须仍经过外层 writer，保留响应统计")
	}
}

func TestSendMessageStreamStopsOnInitialFlushErrorThroughTrace(t *testing.T) {
	stream := &sseTestStream{first: &aipb.StreamChunk{Type: "meta", RequestId: "00000000-0000-4000-8000-000000000001", ThreadId: 1}}
	client := &sseTestAIClient{stream: stream}
	svcCtx := &svc.ServiceContext{AiRpc: client, Validator: svc.NewValidator()}
	writer := &sseFlushErrorWriter{ResponseWriter: httptest.NewRecorder(), err: errors.New("开流 Flush 失败")}
	handler := zerohandler.TraceHandler("sse-test", "/stream")(SendMessageStreamHandler(svcCtx))
	handler.ServeHTTP(writer, newSSETestRequest(sseTestRequestBody))
	if stream.recvCalls.Load() != 1 {
		t.Fatal("首帧 Flush 失败后必须立即退出，不能继续接收 RPC 帧")
	}
	if client.ctx == nil || !errors.Is(client.ctx.Err(), context.Canceled) {
		t.Fatal("初次 Flush 失败后必须取消已建立的 RPC")
	}
}

func TestSendMessageStreamCommitsStatusBeforeFirstFlush(t *testing.T) {
	client := &sseTestAIClient{stream: &sseTestStream{}}
	svcCtx := &svc.ServiceContext{AiRpc: client, Validator: svc.NewValidator()}
	recorder := httptest.NewRecorder()
	writer := &sseStatusTrackingWriter{ResponseWriter: recorder}
	SendMessageStreamHandler(svcCtx)(writer, newSSETestRequest(sseTestRequestBody))
	if writer.firstFlushStatus != http.StatusOK {
		t.Fatalf("首次 Flush 前显式状态 = %d，预期 200", writer.firstFlushStatus)
	}
	if len(writer.statusCodes) != 1 || writer.statusCodes[0] != http.StatusOK {
		t.Fatalf("开流应只显式提交一次 200，实际状态 = %v", writer.statusCodes)
	}
}

func TestSendMessageStreamPreOpenErrorsRemainJSON(t *testing.T) {
	httpx.SetErrorHandlerCtx(xerr.Handler)
	t.Cleanup(func() { httpx.SetErrorHandlerCtx(nil) })
	for _, test := range []struct {
		name string
		body string
		err  error
		code uint32
	}{
		{name: "parse", body: "{", code: xerr.REQUEST_PARAM_ERROR},
		{name: "validation", body: `{"request_id":"invalid","app_id":1,"question":"问题"}`, code: xerr.REQUEST_PARAM_ERROR},
		{name: "blank", body: `{"request_id":"00000000-0000-4000-8000-000000000001","app_id":1,"question":"  "}`, code: xerr.REQUEST_PARAM_ERROR},
		{name: "nul", body: `{"request_id":"00000000-0000-4000-8000-000000000001","app_id":1,"question":"a\u0000b"}`, code: xerr.REQUEST_PARAM_ERROR},
		{name: "rpc", body: sseTestRequestBody, err: xerr.NewErrCode(xerr.SERVICE_UNAVAILABLE), code: xerr.SERVICE_UNAVAILABLE},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := &sseTestAIClient{err: test.err}
			svcCtx := &svc.ServiceContext{AiRpc: client, Validator: svc.NewValidator()}
			recorder := httptest.NewRecorder()
			writer := &sseStatusTrackingWriter{ResponseWriter: recorder}
			SendMessageStreamHandler(svcCtx)(writer, newSSETestRequest(test.body))
			var payload struct {
				Code uint32 `json:"code"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil || payload.Code != test.code {
				t.Fatalf("开流前错误应保持 JSON 信封：code = %d，错误 = %v", payload.Code, err)
			}
			if !strings.HasPrefix(recorder.Header().Get("Content-Type"), "application/json") || recorder.Header().Get("X-Accel-Buffering") != "" || recorder.Flushed {
				t.Fatal("开流前错误不能提前提交或 Flush SSE 响应")
			}
			if len(writer.statusCodes) != 1 {
				t.Fatalf("开流前错误应仅由 JSON 出口提交状态，实际状态 = %v", writer.statusCodes)
			}
		})
	}
}

func TestWriteSSEFrameFlushesThroughWrappedWriter(t *testing.T) {
	recorder := httptest.NewRecorder()
	writer := &sseWrappedWriter{ResponseWriter: &sseWrappedWriter{ResponseWriter: recorder}}
	if err := writeSSEFrame(writer, ": ping\n\n"); err != nil {
		t.Fatal(err)
	}
	if recorder.Body.String() != ": ping\n\n" || !recorder.Flushed {
		t.Fatal("心跳必须经 writer 包装链写入并立即 Flush")
	}
}

func TestWriteStreamChunkMapsEvents(t *testing.T) {
	for _, test := range []struct {
		name     string
		before   int64
		chunk    *aipb.StreamChunk
		terminal bool
		frame    string
	}{
		{"meta", 0, &aipb.StreamChunk{Type: "meta", RequestId: "id", ThreadId: 9}, false, "event: meta\ndata: {\"request_id\":\"id\",\"thread_id\":9}\n\n"},
		{"delta", 9, &aipb.StreamChunk{Type: "delta", Text: "内容"}, false, "event: delta\ndata: {\"text\":\"内容\"}\n\n"},
		{"error", 9, &aipb.StreamChunk{Type: "error", Text: "暂不可用"}, true, "event: error\ndata: {\"message\":\"暂不可用\"}\n\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			state := streamState{req: &types.AiSendMessageReq{RequestId: "id"}, threadId: test.before}
			terminal, err := state.writeChunk(recorder, test.chunk)
			if err != nil || terminal != test.terminal || !recorder.Flushed || recorder.Body.String() != test.frame {
				t.Fatalf("事件帧 = %q，预期 %q，错误 %v", recorder.Body.String(), test.frame, err)
			}
		})
	}
}

func TestStreamRejectsMissingOrInconsistentFrames(t *testing.T) {
	for _, test := range []struct {
		name   string
		before int64
		chunk  *aipb.StreamChunk
	}{
		{"无终帧", 9, nil},
		{"未知事件", 9, &aipb.StreamChunk{Type: "unknown"}},
		{"增量缺少会话", 0, &aipb.StreamChunk{Type: "delta", Text: "private"}},
		{"会话标识重复", 9, &aipb.StreamChunk{Type: "meta", RequestId: "id", ThreadId: 9}},
		{"请求错配", 0, &aipb.StreamChunk{Type: "meta", RequestId: "wrong", ThreadId: 9}},
		{"会话错配", 0, &aipb.StreamChunk{Type: "meta", RequestId: "id", ThreadId: 8}},
		{"结果为空", 9, &aipb.StreamChunk{Type: "done"}},
		{"成功但答案为空", 9, &aipb.StreamChunk{Type: "done", Message: &aipb.Message{Id: 1, RequestId: "id", ThreadId: 9, Status: "succeeded"}}},
		{"成功但答案全为空白", 9, &aipb.StreamChunk{Type: "done", Message: &aipb.Message{Id: 1, RequestId: "id", ThreadId: 9, Status: "succeeded", Answer: " \t\n　"}}},
		{"结果错配", 9, &aipb.StreamChunk{Type: "done", Message: &aipb.Message{Id: 1, RequestId: "wrong", ThreadId: 9, Status: "succeeded", Answer: "private"}}},
		{"结果未确认", 9, &aipb.StreamChunk{Type: "done", Message: &aipb.Message{Id: 1, RequestId: "id", ThreadId: 9, Status: "unknown", Answer: "private"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			state := streamState{req: &types.AiSendMessageReq{RequestId: "id", ThreadId: 9}, threadId: test.before}
			terminal, err := state.writeChunk(recorder, test.chunk)
			if err != nil || !terminal || state.delivered || !recorder.Flushed || !strings.HasPrefix(recorder.Body.String(), "event: error\n") || strings.Contains(recorder.Body.String(), "private") {
				t.Fatal("异常事件必须中止，仅发出安全错误")
			}
		})
	}
}

func TestWriteStreamChunkPropagatesWriteError(t *testing.T) {
	writeErr := errors.New("写入失败")
	for _, event := range []string{"meta", "delta", "done", "error"} {
		t.Run(event, func(t *testing.T) {
			writer := &sseWriteFailureWriter{ResponseWriter: httptest.NewRecorder(), err: writeErr}
			state := streamState{req: &types.AiSendMessageReq{RequestId: "id"}, threadId: 9}
			if event == "meta" {
				state.threadId = 0
			}
			chunk := &aipb.StreamChunk{Type: event, Text: "内容", RequestId: "id", ThreadId: 9, Message: &aipb.Message{Id: 1, RequestId: "id", ThreadId: 9, Status: "succeeded", Answer: "结果"}}
			terminal, err := state.writeChunk(writer, chunk)
			if !errors.Is(err, writeErr) || terminal != (event == "done" || event == "error") {
				t.Fatalf("终帧 = %v，错误 = %v；事件必须传递写入错误", terminal, err)
			}
		})
	}
}

func TestAIStreamDoneContainsCommittedMessage(t *testing.T) {
	result := &aipb.Message{Id: 1, RequestId: "id", ThreadId: 9, Status: "succeeded", Question: "问题", Answer: "结果", CreatedAt: 123,
		Sources: []*aipb.Source{{Title: "文档", Content: "实际条款"}}}
	recorder := httptest.NewRecorder()
	state := streamState{req: &types.AiSendMessageReq{RequestId: "id", Question: "问题"}, threadId: 9}
	terminal, err := state.writeChunk(recorder, &aipb.StreamChunk{Type: "done", Message: result})
	if err != nil || !terminal || !recorder.Flushed {
		t.Fatalf("done 必须 Flush 并结束流：终帧 = %v，错误 = %v", terminal, err)
	}
	data := strings.TrimSuffix(strings.TrimPrefix(recorder.Body.String(), "event: done\ndata: "), "\n\n")
	var payload types.AiMessageResp
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatal(err)
	}
	msg := payload.Message
	if msg.Id != 1 || msg.ThreadId != 9 || msg.RequestId != "id" || msg.Question != "问题" || msg.Answer != "结果" || msg.Status != "succeeded" || msg.CreatedAt != 123 {
		t.Fatal("done 必须保留完整的已提交消息")
	}
	if !strings.Contains(data, `"tokens":null`) || len(msg.Sources) != 1 || msg.Sources[0].Title != "文档" || msg.Sources[0].Content != "实际条款" {
		t.Fatal("done 必须保留资料引用和未知用量")
	}
}

type sseWriteFailureWriter struct {
	http.ResponseWriter
	short      bool
	err        error
	flushCalls int
}

func (w *sseWriteFailureWriter) Write(payload []byte) (int, error) {
	if w.short {
		n, _ := w.ResponseWriter.Write(payload[:len(payload)-1])
		return n, w.err
	}
	return 0, w.err
}

func (w *sseWriteFailureWriter) Flush() {
	w.flushCalls++
}

type sseFlushErrorWriter struct {
	http.ResponseWriter
	err error
}

func (w *sseFlushErrorWriter) FlushError() error {
	return w.err
}

func (w *sseFlushErrorWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type sseWrappedWriter struct {
	http.ResponseWriter
}

func (w *sseWrappedWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type sseCountingWriter struct {
	http.ResponseWriter
	written int
}

func (w *sseCountingWriter) Write(payload []byte) (int, error) {
	n, err := w.ResponseWriter.Write(payload)
	w.written += n
	return n, err
}

func (w *sseCountingWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type sseStatusTrackingWriter struct {
	http.ResponseWriter
	statusCodes      []int
	firstFlushStatus int
}

func (w *sseStatusTrackingWriter) WriteHeader(code int) {
	w.statusCodes = append(w.statusCodes, code)
	w.ResponseWriter.WriteHeader(code)
}

func (w *sseStatusTrackingWriter) FlushError() error {
	if len(w.statusCodes) > 0 {
		w.firstFlushStatus = w.statusCodes[0]
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

const sseTestRequestBody = `{"request_id":"00000000-0000-4000-8000-000000000001","app_id":4,"question":"问题"}`

func newSSETestRequest(body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/stream", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	return request.WithContext(context.WithValue(request.Context(), middleware.CtxKeyUserID, int64(1)))
}

type sseTestAIClient struct {
	aiservice.AiService
	ctx     context.Context
	stream  aipb.AiService_SendMessageStreamClient
	err     error
	request *aipb.SendMessageRequest
}

func (c *sseTestAIClient) SendMessageStream(ctx context.Context, req *aipb.SendMessageRequest, _ ...grpc.CallOption) (aipb.AiService_SendMessageStreamClient, error) {
	c.ctx = ctx
	c.request = req
	return c.stream, c.err
}

func TestSendMessageStreamForwardsAppScopeAndRejectsEOF(t *testing.T) {
	client := &sseTestAIClient{stream: &sseTestStream{}}
	svcCtx := &svc.ServiceContext{AiRpc: client, Validator: svc.NewValidator()}
	svcCtx.Config.AiRpc = &zrpc.RpcClientConf{Timeout: 5000}
	handler := SendMessageStreamHandler(svcCtx)
	recorder := httptest.NewRecorder()
	start := time.Now()
	handler(recorder, newSSETestRequest(sseTestRequestBody))
	if deadline, ok := client.ctx.Deadline(); !ok || deadline.Before(start.Add(5*time.Second)) || deadline.After(time.Now().Add(5*time.Second)) {
		t.Fatal("AI 流式请求应遵守配置中更短的 RPC 超时")
	}
	if client.request == nil || client.request.AppId != 4 || client.request.ThreadId != 0 || client.request.Question != "问题" {
		t.Fatal("HTTP 到 RPC 的转换丢失应用范围")
	}
	if !strings.HasPrefix(recorder.Body.String(), "event: error\n") {
		t.Fatal("流缺少终帧必须返回错误")
	}
}

type sseTestStream struct {
	grpc.ClientStream
	first     *aipb.StreamChunk
	recvCalls atomic.Int64
}

func (s *sseTestStream) Recv() (*aipb.StreamChunk, error) {
	if s.recvCalls.Add(1) == 1 && s.first != nil {
		return s.first, nil
	}
	return nil, io.EOF
}
