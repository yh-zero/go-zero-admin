import { queryOptions } from '@tanstack/react-query';
import { fetchMyNotifications } from '../api/notification';
import type { ListMyNotificationsReq } from '../api/types';
import { queryKeys } from './queryKeys';

type UnreadCount = { requestId: number; unread_count: number };
let nextRequestId = 0;

export async function fetchNotificationSnapshot(params: ListMyNotificationsReq) {
  const requestId = ++nextRequestId;
  return { ...await fetchMyNotifications(params), requestId };
}

export const unreadQuery = queryOptions({
  queryKey: [queryKeys.notificationUnread],
  queryFn: async (): Promise<UnreadCount> => {
    const { requestId, unread_count } = await fetchNotificationSnapshot({ unread_count_only: true, page_size: 1 });
    return { requestId, unread_count };
  },
  // 列表回填和轮询都经过这里，按发起顺序保留最近一次成功的结果。
  structuralSharing: (previous, incoming) => {
    const cached = previous as UnreadCount | undefined;
    return cached && cached.requestId > (incoming as UnreadCount).requestId ? cached : incoming;
  },
  refetchInterval: 30_000,
});
