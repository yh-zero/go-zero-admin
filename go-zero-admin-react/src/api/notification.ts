import { apiGet, apiPost } from '../utils/request';
import type { CreateNotificationReq, ListMyNotificationsReq, ListMyNotificationsResp, ListNotificationsReq, NotificationInfo, PageResult } from './types';
export const fetchMyNotifications = (params: ListMyNotificationsReq) => apiGet<ListMyNotificationsResp>('/sys/notification/my', params);
export const readNotification = (data: { id?: number; all?: boolean }) => apiPost('/sys/notification/my/read', data);
export const fetchNotifications = (params: ListNotificationsReq) => apiGet<PageResult<NotificationInfo>>('/sys/notification', params);
export const createNotification = (data: CreateNotificationReq) => apiPost<NotificationInfo>('/sys/notification', data);
export const offlineNotification = (id: number) => apiPost('/sys/notification/' + id + '/offline');
