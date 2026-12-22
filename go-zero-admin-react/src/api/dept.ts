import { apiDelete, apiGet, apiPost, apiPut } from '../utils/request';
import type {
  CreateDeptReq,
  DeptInfo,
  GetDepartmentDirectoryReq,
  GetDepartmentDirectoryResp,
  GetDeptTreeReq,
  ListResult,
  MyDeptInfo,
  UpdateDeptReq,
} from './types';

export function fetchDeptTree(params: GetDeptTreeReq = {}) {
  return apiGet<ListResult<DeptInfo>>('/sys/dept/tree', params);
}

export async function fetchMyDepts(): Promise<MyDeptInfo[]> {
  const { list } = await apiGet<ListResult<MyDeptInfo>>('/sys/dept/my', { compact: true });
  // 旧服务仍返回完整部门。缓存只保留切换选项，未分配部门由默认选项表示。
  return (list ?? []).filter(dept => Number.isSafeInteger(dept.id) && dept.id > 0).map(({ id, name }) => ({ id, name }));
}

export function fetchDepartmentDirectory(params: GetDepartmentDirectoryReq, signal?: AbortSignal) {
  return apiGet<GetDepartmentDirectoryResp>('/sys/dept/directory', params, { signal });
}

export function createDept(data: CreateDeptReq) {
  return apiPost('/sys/dept/create', data);
}

export function updateDept(id: number, data: Omit<UpdateDeptReq, 'id'>) {
  return apiPut(`/sys/dept/${id}`, data);
}

export function deleteDept(id: number) {
  return apiDelete(`/sys/dept/${id}`);
}
