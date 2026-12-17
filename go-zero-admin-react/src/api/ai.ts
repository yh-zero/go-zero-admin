import { apiDelete, apiGet, apiPost, apiPut } from '../utils/request';
import type {
  AiApp, AiAppsQuery, AiCallsQuery, AiCallsResp, AiManagedApp, AiMessage, AiOptions,
  AiSaveAppReq, AiThread, AiThreadResp, ListResult, PageResult,
} from './types';

const base = '/sys/ai';
export const fetchAiApps = (params: AiAppsQuery) => apiGet<PageResult<AiManagedApp>>(base + '/apps', params);
export const fetchAiOptions = () => apiGet<AiOptions>(base + '/options');
export const saveAiApp = (data: AiSaveAppReq, id?: number) => id
  ? apiPut<{ id: number }>(base + '/apps/' + id, data)
  : apiPost<{ id: number }>(base + '/apps', data);
export const grantAiRoles = ({ id, version }: AiManagedApp, role_ids: number[]) =>
  apiPut(base + '/apps/' + id + '/roles', { role_ids, version });
export const testAiApp = (id: number) => apiPost(base + '/apps/' + id + '/test');
export const deleteAiApp = ({ id, version }: AiManagedApp) => apiDelete(base + '/apps/' + id + '?version=' + version);
export const fetchAiCalls = (params: AiCallsQuery) => apiGet<AiCallsResp>(base + '/calls', params);
export const fetchAiWorkspace = () => apiGet<ListResult<AiApp>>(base + '/workspace');
export const fetchAiThreads = (keyword: string, page: number, signal: AbortSignal) =>
  apiGet<PageResult<AiThread>>(base + '/threads', { keyword, page, page_size: 20 }, { signal });
export const fetchAiThread = (id: number, page: number, signal: AbortSignal) =>
  apiGet<AiThreadResp>(base + '/threads/' + id, { page, page_size: 20 }, { signal });
export const fetchAiRequest = (requestId: string) =>
  apiGet<{ message: AiMessage }>(base + '/requests/' + encodeURIComponent(requestId));
