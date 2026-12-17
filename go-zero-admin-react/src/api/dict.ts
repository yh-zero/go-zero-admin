import { apiDelete, apiGet, apiPost, apiPut } from '../utils/request';
import type { CreateDictReq, DictInfo, GetDictListReq, PageResult, UpdateDictReq } from './types';

export const fetchDicts = (params: GetDictListReq) => apiGet<PageResult<DictInfo>>('/sys/dict/list', params);
export type DictTarget = Pick<DictInfo, 'id' | 'code'>;

export async function fetchDictByCode({ id, code }: DictTarget): Promise<DictInfo> {
  const result = await apiGet<{ dict: DictInfo }>(`/sys/dict/code/${encodeURIComponent(code)}`);
  if (!result.dict?.id || !Array.isArray(result.dict.items)) throw new Error('字典详情或字典项未完整加载，请重新获取详情。');
  if (result.dict.id !== id || result.dict.code !== code) throw new Error('字典编码或归属已变化，请关闭后刷新列表。');
  return result.dict;
}
export const createDict = (data: CreateDictReq) => apiPost('/sys/dict/create', data);
export const updateDict = (id: number, data: UpdateDictReq) => apiPut(`/sys/dict/${id}`, data);
export const deleteDict = (id: number) => apiDelete(`/sys/dict/${id}`);
