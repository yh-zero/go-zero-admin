import { useMemo, useState } from 'react';
import { useInfiniteQuery, type InfiniteData, type QueryClient } from '@tanstack/react-query';
import { fetchAiThread, fetchAiThreads } from '../../api/ai';
import type { AiMessage, AiThreadQuery, AiThreadResp, AiThreadsQuery, AiThreadsResp } from '../../api/types';
import { captureQueryIdentity, invalidateData, isCurrentIdentity } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';

const pageSize = 20;
const firstPage = { page: 1 };

// 新版服务按游标续查。滚动升级期间旧 API 没有 has_more，继续用原来的页码。
function nextThreads(page: AiThreadsResp, pages: AiThreadsResp[]): AiThreadsQuery | undefined {
  const last = page.list.at(-1);
  if (!last) return;
  if (page.has_more === undefined) return pages.length * pageSize < page.total ? { page: pages.length + 1 } : undefined;
  if (page.has_more) return { before_updated_at: last.updated_at, before_id: last.id };
}

function nextMessages(page: AiThreadResp, pages: AiThreadResp[]): AiThreadQuery | undefined {
  const first = page.list[0];
  if (!first) return;
  if (page.has_more === undefined) return pages.length * pageSize < page.total ? { page: pages.length + 1 } : undefined;
  if (page.has_more) return { before_id: first.id };
}

function unique<T extends { id: number }>(items: T[]) {
  return Array.from(new Map(items.map(item => [item.id, item])).values());
}

function messages(pages: AiThreadResp[]) {
  return unique(pages.toReversed().flatMap(page => page.list));
}

// 只在同一会话的两段数据有重叠时保留旧页。跨标签页新增超过一屏时从最新页重新续查，避免静默跳过中间消息。
function mergeMessages(latest: AiThreadResp, old: AiThreadResp | undefined): AiThreadResp {
  if (!old || !latest.has_more || latest.thread.id !== old.thread.id || latest.thread.app_id !== old.thread.app_id
    || latest.thread.app_version !== old.thread.app_version) return latest;
  const first = latest.list[0];
  if (!first) return latest;
  const index = old.list.findIndex(item => item.id === first.id);
  if (index <= 0) return latest;
  const list = [...old.list.slice(0, index), ...latest.list];
  if (list.length > latest.total) return latest;
  return { ...latest, list, has_more: list.length < latest.total };
}

type MessagePages = InfiniteData<AiThreadResp, AiThreadQuery>;

// 无限查询失效会逐页重取。发送完成后只刷新最新一页，既有消息折叠成一页等待核对。
// 会话标题会因部门授权、改名或重排失效，重新读取搜索结果时不跨页沿用旧标题。
export async function refreshAfterSend(client: QueryClient, identity: ReturnType<typeof captureQueryIdentity>, threadId?: number) {
  const roots: string[] = [queryKeys.aiCalls];
  // 新会话由面板首次挂载查询，避免取消后发起第二次相同请求。
  if (threadId) {
    const history = { queryKey: [queryKeys.aiMessages, threadId] };
    await client.cancelQueries(history);
    if (!isCurrentIdentity(identity)) return;
    client.setQueriesData<MessagePages>(history, data => {
      if (!data || data.pages.length < 2) return;
      const list = messages(data.pages);
      const page = { ...data.pages[0], list, has_more: data.pages.at(-1)!.has_more };
      return { pages: [page], pageParams: [firstPage] };
    });
    roots.push(queryKeys.aiMessages);
  }
  if (!isCurrentIdentity(identity)) return;
  await Promise.all([
    client.resetQueries({ queryKey: [queryKeys.aiThreads] }),
    invalidateData(client, roots, { identity }),
  ]);
}

// 暂时性故障允许保留本次已确认的内容，拒绝访问和已删除的资源不回显。
export function deniesHistory(error: Error | null) {
  return !!error && !(error instanceof ApiError && error.code >= 500 && error.code < 600);
}

function useReadable(error: Error | null, success: boolean) {
  // 撤权后重试碰到 5xx 也不能恢复旧快照，只有成功重读才能恢复展示。
  const [restricted, setRestricted] = useState(false);
  const next = deniesHistory(error) || (restricted && !success);
  if (next !== restricted) setRestricted(next);
  return !next;
}

export function useAiThreads(keyword: string, workspaceUpdatedAt: number) {
  const query = useInfiniteQuery({
    queryKey: [queryKeys.aiThreads, keyword, workspaceUpdatedAt], initialPageParam: firstPage as AiThreadsQuery,
    staleTime: 0, gcTime: 0,
    queryFn: ({ pageParam, signal }) => fetchAiThreads({ ...pageParam, keyword, page_size: pageSize }, signal),
    getNextPageParam: nextThreads,
  });
  const readable = useReadable(query.error, query.isSuccess);
  const list = useMemo(() => readable && query.data
    ? unique(query.data.pages.flatMap(page => page.list)) : [], [query.data, readable]);
  return { query, list, readable };
}

export function useAiMessages(threadId: number | undefined, workspaceUpdatedAt: number, last?: AiMessage) {
  const query = useInfiniteQuery({
    queryKey: [queryKeys.aiMessages, threadId, workspaceUpdatedAt], enabled: !!threadId,
    initialPageParam: firstPage as AiThreadQuery, staleTime: 0, gcTime: 0,
    queryFn: async ({ pageParam, signal, client, queryKey }) => {
      const page = await fetchAiThread(threadId!, { ...pageParam, page_size: pageSize }, signal);
      if (pageParam.page !== 1) return page;
      const previous = client.getQueryData<MessagePages>(queryKey);
      return mergeMessages(page, previous?.pages.length === 1 ? previous.pages[0] : undefined);
    },
    getNextPageParam: nextMessages,
  });
  const readable = useReadable(query.error, query.isSuccess);
  const entries = useMemo(() => {
    if (!readable) return [];
    const list = messages(query.data?.pages ?? []);
    if (last && last.thread_id === threadId) {
      const index = list.findIndex(entry => entry.id === last.id);
      if (index < 0) list.push(last);
      else if (list[index].status === 'running') list[index] = last;
    }
    return list;
  }, [query.data, readable, last, threadId]);
  return { query, entries, thread: query.data?.pages[0]?.thread, readable };
}
