import { ApiError } from '../utils/response';
import { prepareStreamHeaders } from '../utils/request';
import { requiredWritePermission } from '../utils/permissions';
import { useAuthStore } from '../stores/auth';
import type { AiMessage, AiSendMessageReq, AiStreamMeta } from './types';

export interface AiStreamHandlers {
  onDispatch?: () => void;
  onMeta?: (meta: AiStreamMeta) => void;
  onDelta?: (content: string) => void;
}

const streamUrl = '/sys/ai/messages/stream';
const protocolError = () => new ApiError(500, '流式响应不完整或标识不一致，请重查本次结果');
const rejectionCodes = new Set([400, 401, 402, 403, 404, 409, 429]);

// 只有开流前可明确判定的拒绝才允许直接恢复输入。传输失败仍须按原请求号查询。
export class AiSendRejected extends ApiError {}

// 流式增量只用于显示，完整终帧或按原请求号查询才能确认最终结果。
export async function sendAiMessageStream(data: AiSendMessageReq, handlers: AiStreamHandlers, signal?: AbortSignal): Promise<AiMessage> {
  signal?.throwIfAborted();
  const initial = useAuthStore.getState();
  const required = requiredWritePermission('POST', streamUrl);
  if (required && (!initial.permissionsReady || !initial.permCodes.includes(required))) {
    throw new ApiError(403, '操作权限未加载或已变化，请重新加载权限后重试');
  }
  const controller = new AbortController();
  function ensureCurrent() {
    signal?.throwIfAborted();
    const current = useAuthStore.getState();
    if (current.sessionId !== initial.sessionId || current.sessionVersion !== initial.sessionVersion
      || current.departmentVersion !== initial.departmentVersion || current.isLoggingOut
      || !current.permissionsReady || (required && !current.permCodes.includes(required))) {
      throw new DOMException('身份或权限已变化', 'AbortError');
    }
    controller.signal.throwIfAborted();
  }
  const unsubscribe = useAuthStore.subscribe(() => {
    try { ensureCurrent(); } catch (error) { controller.abort(error); }
  });
  const combined = signal ? AbortSignal.any([signal, controller.signal]) : controller.signal;
  const timeout = setTimeout(() => controller.abort(new DOMException('AI 请求超时，请重查本次结果', 'TimeoutError')), 130_000);
  let reader: ReadableStreamDefaultReader<string> | undefined;
  const cancelReader = () => { void reader?.cancel().catch(() => undefined); };
  combined.addEventListener('abort', cancelReader, { once: true });
  try {
    const headers = await prepareStreamHeaders(streamUrl);
    ensureCurrent();
    const base = import.meta.env.VITE_API_BASE_URL || '/v1';
    let response: Response;
    try {
      handlers.onDispatch?.();
      response = await fetch(base + streamUrl, { method: 'POST', headers, body: JSON.stringify(data), signal: combined });
    } catch (error) {
      if (combined.aborted) throw combined.reason;
      if (error instanceof DOMException && error.name === 'AbortError') throw error;
      throw new ApiError(500, '无法连接服务，请确认服务已启动');
    }
    ensureCurrent();
    if (!response.ok || !response.body) throw await readEnvelopeError(response);
    if (!(response.headers.get('Content-Type') ?? '').includes('text/event-stream')) throw await readEnvelopeError(response);
    let meta: AiStreamMeta | undefined;
    reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let buffer = '';
    for (;;) {
      const { done, value } = await reader.read();
      ensureCurrent();
      if (done) break;
      buffer += value;
      let separator = /\r?\n\r?\n/.exec(buffer);
      while (separator) {
        const frame = parseFrame(buffer.slice(0, separator.index));
        buffer = buffer.slice(separator.index + separator[0].length);
        separator = /\r?\n\r?\n/.exec(buffer);
        if (!frame) continue;
        ensureCurrent();
        const payload = readObject(frame.data);
        if (frame.event === 'error') {
          throw new ApiError(500, typeof payload.message === 'string' ? payload.message : '应用调用失败');
        }
        if (frame.event === 'meta') {
          if (meta || payload.request_id !== data.request_id || !positiveInteger(payload.thread_id)
            || (data.thread_id && payload.thread_id !== data.thread_id)) throw protocolError();
          meta = { thread_id: payload.thread_id, request_id: data.request_id };
          handlers.onMeta?.(meta);
        } else if (frame.event === 'delta') {
          if (!meta || typeof payload.text !== 'string') throw protocolError();
          handlers.onDelta?.(payload.text);
        } else if (frame.event === 'done') {
          if (!meta) throw protocolError();
          const result = checkAiMessage(payload.message, data, meta.thread_id);
          if (result.status !== 'succeeded') throw protocolError();
          return result;
        }
      }
    }
    throw new ApiError(500, '流式响应中断，请重查本次结果');
  } finally {
    clearTimeout(timeout);
    unsubscribe();
    combined.removeEventListener('abort', cancelReader);
    // 终帧已足够确认结果，无需等待代理关闭连接；失败同样释放reader。
    if (reader) { await reader.cancel().catch(() => undefined); reader.releaseLock(); }
  }
}

function parseFrame(frame: string): { event: string; data: string } | undefined {
  let event = '';
  const data: string[] = [];
  for (const line of frame.split(/\r?\n/)) {
    if (line.startsWith('event:')) event = line.slice(6).trim();
    else if (line.startsWith('data:')) data.push(line.slice(5).trimStart());
  }
  return event && data.length ? { event, data: data.join('\n') } : undefined;
}

function readObject(raw: string): Record<string, unknown> {
  try {
    const value = JSON.parse(raw) as unknown;
    if (value && typeof value === 'object' && !Array.isArray(value)) return value as Record<string, unknown>;
  } catch { /* 损坏终帧不得被当成成功。 */ }
  throw protocolError();
}
const positiveInteger = (value: unknown): value is number => Number.isSafeInteger(value) && Number(value) > 0;
const nonNegativeInteger = (value: unknown): value is number => Number.isSafeInteger(value) && Number(value) >= 0;

export function checkAiMessage(value: unknown, request: AiSendMessageReq, threadId = request.thread_id): AiMessage {
  const msg = value as AiMessage;
  if (!msg || !positiveInteger(msg.id) || !positiveInteger(msg.thread_id)
    || (threadId && msg.thread_id !== threadId) || msg.request_id !== request.request_id
    || msg.question !== request.question || typeof msg.answer !== 'string'
    || (msg.status === 'succeeded' && !msg.answer.length)
    || !['running', 'succeeded', 'failed', 'timeout', 'cancelled', 'unknown'].includes(msg.status)
    || !(msg.tokens === null || nonNegativeInteger(msg.tokens)) || !nonNegativeInteger(msg.created_at)
    || !Array.isArray(msg.sources) || msg.sources.some(item =>
      !item || typeof item.title !== 'string' || typeof item.content !== 'string')) throw protocolError();
  return msg;
}
async function readEnvelopeError(response: Response): Promise<ApiError> {
  try {
    const envelope = await response.json() as { code?: unknown; msg?: unknown };
    if (typeof envelope?.code === 'number' && envelope.code !== 200) {
      const { code, msg } = envelope;
      const message = typeof msg === 'string' && msg.trim() ? msg : undefined;
      // 已确认的限额服务或连接配置拒绝走 HTTP 200 业务信封，网关 HTTP 503 不能证明未执行。
      if ((rejectionCodes.has(code) && (response.status === 200 || response.status === code)) ||
        (response.status === 200 && code === 503 && message)) {
        return new AiSendRejected(code, message ?? '请求失败');
      }
      return new ApiError(code, message ?? '请求失败');
    }
  } catch { /* 非信封响应按HTTP状态处理。 */ }
  const message = '请求失败（HTTP ' + response.status + '）';
  if (rejectionCodes.has(response.status)) return new AiSendRejected(response.status, message);
  return new ApiError(response.ok ? 500 : response.status || 500, message);
}
