import { useEffect, useRef } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { fetchAiRequest } from '../../api/ai';
import { AiSendRejected, checkAiMessage, sendAiMessageStream } from '../../api/aiStream';
import type { AiMessage, AiSendMessageReq } from '../../api/types';
import { syncAuthFromStorage, useAuthStore } from '../../stores/auth';
import { captureQueryIdentity, invalidateData, isCurrentIdentity } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';
import { refreshAfterSend } from './useAiHistory';

export interface Pending { request: AiSendMessageReq; threadId?: number; answer: string; notice?: string; missing?: boolean }
const unconfirmed = '结果尚未确认，已保留问题。请重新查询，避免重复发送。';
interface SendOptions {
  pending?: Pending;
  setPending: (value?: Pending) => void;
  onChangeBusy: (busy: boolean) => void;
  onSaved: (message: AiMessage) => void;
  onRejected: (request: AiSendMessageReq, text?: string) => void;
}

export function useAiSend({ pending, setPending, onSaved, onRejected, onChangeBusy }: SendOptions) {
  const client = useQueryClient();
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => {
    active.current?.abort();
    active.current = null;
  }, []);
  // 应用列表刷新失败会卸载对话面板。恢复同一版应用时，原流已取消，保留原请求供核对。
  useEffect(() => {
    if (pending && !pending.notice && !active.current) setPending({ ...pending, notice: unconfirmed });
  }, [pending, setPending]);
  function current(identity: ReturnType<typeof captureQueryIdentity>, controller: AbortController) {
    const auth = useAuthStore.getState();
    return active.current === controller && isCurrentIdentity(identity)
      && auth.permissionsReady && auth.permCodes.includes('ai:chat:use');
  }
  const operation = useMutation({
    // 不把离线时的提交排队到网络恢复后再发送。
    networkMode: 'always',
    gcTime: 0,
    mutationFn: async ({ attempt, lookup, identity, controller }: {
      attempt: Pending; lookup: boolean; identity: ReturnType<typeof captureQueryIdentity>; controller: AbortController;
    }) => {
      if (!current(identity, controller)) return;
      const { request } = attempt;
      let saved: AiMessage | undefined;
      if (!lookup) {
        let frame = 0;
        let dispatched = false;
        try {
          saved = await sendAiMessageStream(request, {
            onDispatch: () => { dispatched = true; },
            onMeta: meta => { attempt.threadId = meta.thread_id; },
            onDelta: text => {
              attempt.answer += text;
              if (!frame) frame = requestAnimationFrame(() => {
                frame = 0;
                if (current(identity, controller)) setPending({ ...attempt });
              });
            },
          }, controller.signal);
        } catch (error) {
          if (!current(identity, controller)) return;
          if (!dispatched || (!attempt.threadId && error instanceof AiSendRejected)) {
            setPending(undefined);
            onRejected(request, error instanceof ApiError ? error.message : '请求未发送，已恢复输入');
            if (error instanceof ApiError && [403, 404, 409].includes(error.code)) {
              // 工作台重新加载时会用新的授权快照读取会话和消息。
              await invalidateData(client, [queryKeys.aiWorkspace], { identity });
            }
            return;
          }
        } finally {
          cancelAnimationFrame(frame);
        }
      }
      syncAuthFromStorage(true);
      if (!current(identity, controller)) return;
      // 中断后只重查原请求，切换会话、部门或卸载页面时绝不借新身份查询。
      if (!saved) {
        setPending({ ...attempt, notice: '正在核对本次结果…' });
        try {
          const result = await fetchAiRequest(request.request_id);
          saved = checkAiMessage(result.message, request, attempt.threadId);
        } catch (error) {
          const missing = error instanceof ApiError && error.code === 404;
          if (current(identity, controller)) setPending({ ...attempt, missing, notice: missing
            ? '暂未查到请求，建议先重查。取回后再次发送可能重复执行。'
            : unconfirmed });
          return;
        }
      }
      if (!current(identity, controller)) return;
      if (saved.status === 'running') {
        setPending({ ...attempt, threadId: saved.thread_id, notice: '请求仍在处理中，请稍后重查。' });
        return;
      }
      setPending(undefined);
      onSaved(saved);
      await refreshAfterSend(client, identity, request.thread_id);
    },
    onSettled: () => { active.current = null; onChangeBusy(false); },
  });
  function run(attempt: Pending, lookup = false) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    onChangeBusy(true);
    setPending({ ...attempt });
    operation.mutate({ attempt, lookup, controller, identity: captureQueryIdentity() });
  }
  return {
    pending, busy: operation.isPending,
    send: (request: AiSendMessageReq) => run({ request, answer: '' }),
    cancel: () => active.current?.abort(),
    recheck: () => { if (pending) run({ ...pending, missing: false }, true); },
    recover: () => {
      if (!pending?.missing || active.current) return;
      setPending(undefined);
      onRejected(pending.request);
    },
  };
}
