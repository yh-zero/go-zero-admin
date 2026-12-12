import { apiDelete, apiGet, apiPost } from '../utils/request';
import type { CreateTenantReq, CreateTenantResp, GetTenantListReq, GetTenantResp, PageResult, TenantInfo } from './types';

export const fetchTenants = (params: GetTenantListReq) =>
  apiGet<PageResult<TenantInfo>>('/sys/tenant/list', params);
export const fetchTenant = (id: number) => apiGet<GetTenantResp>(`/sys/tenant/${id}`);
export const createTenant = (data: CreateTenantReq) => apiPost<CreateTenantResp>('/sys/tenant/create', data);

type TenantTarget = Pick<TenantInfo, 'id' | 'instance_id'>;

export const startTenant = ({ id, instance_id }: TenantTarget) =>
  apiPost(`/sys/tenant/${id}/start`, { instance_id });
export const stopTenant = ({ id, instance_id }: TenantTarget) =>
  apiPost(`/sys/tenant/${id}/stop`, { instance_id });
export const deleteTenant = ({ id, instance_id }: TenantTarget, confirmSlug: string) =>
  apiDelete(`/sys/tenant/${id}`, { instance_id, confirm_slug: confirmSlug });
export const resetTenantAdmin = ({ id, instance_id }: TenantTarget) =>
  apiPost<{ new_password: string }>(`/sys/tenant/${id}/reset-admin`, { instance_id });
