import { apiDelete, apiGet, apiPost } from '../utils/request';
import type { ApiInfo, GetApiListReq, PageResult, SyncApiResp } from './types';

export const fetchApiResources = (params: GetApiListReq) => apiGet<PageResult<ApiInfo>>('/sys/api/list', params);
export async function fetchApiOptions(): Promise<ApiInfo[]> {
  const resources: ApiInfo[] = [];
  for (let page = 1; ; page++) {
    const result = await fetchApiResources({ page, page_size: 100 });
    resources.push(...result.list);
    if (resources.length >= result.total || result.list.length === 0) return resources;
  }
}
export const deleteApiResource = (id: number) => apiDelete(`/sys/api/${id}`);
export const syncApiResources = () => apiPost<SyncApiResp>('/sys/api/sync');
