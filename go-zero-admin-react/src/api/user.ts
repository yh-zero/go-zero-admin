import { apiDelete, apiGet, apiPost, apiPut } from '../utils/request';
import type {
  CreateUserReq, GetSecurityEventsReq, GetUserListReq, PageResult, SecurityEventsResp, UpdateUserReq, UserDetail, UserEffectivePermissions, UserImportReq, UserImportResp, UserInfo,
} from './types';

export const fetchUsers = (params: GetUserListReq) => apiGet<PageResult<UserInfo>>('/sys/user/list', params);
export async function fetchUser(id: number): Promise<UserDetail> {
  return (await apiGet<{ user: UserDetail }>(`/sys/user/${id}`)).user;
}
export const createUser = (values: CreateUserReq) => apiPost('/sys/user/create', values);
export const updateUser = (id: number, values: UpdateUserReq) => apiPut(`/sys/user/${id}`, values);
export const deleteUser = (id: number) => apiDelete(`/sys/user/${id}`);
export const resetUserPassword = (id: number, newPassword: string) =>
  apiPost(`/sys/user/${id}/password`, { new_password: newPassword });
export const fetchUserSecurityEvents = (id: number, params: GetSecurityEventsReq = {}) =>
  apiGet<SecurityEventsResp>(`/sys/user/${id}/security-events`, params);
export const unlockUserSecurity = (id: number) => apiPost(`/sys/user/${id}/security/unlock`);
export const revokeUserSessions = (id: number) => apiPost(`/sys/user/${id}/security/revoke-sessions`);
export const fetchUserEffectivePermissions = (id: number, deptId?: number, signal?: AbortSignal) =>
  apiGet<UserEffectivePermissions>(`/sys/user/${id}/permissions`, deptId === undefined ? undefined : { dept_id: deptId }, { signal });
export const importUsers = (values: UserImportReq) => apiPost<UserImportResp>('/sys/user/import', values);
