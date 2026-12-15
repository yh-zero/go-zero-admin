import type { QueryClient } from '@tanstack/react-query';
import type { DeptInfo, MyMenusResp } from '../api/types';
import { useAuthStore } from '../stores/auth';
import { legacyPermCodesKey, queryKeys } from './queryKeys';

async function invalidateData(client: QueryClient, roots: string[]): Promise<void> {
  // 无缓存的在途请求也必须取消，避免旧响应在写入后重新填入缓存。
  await Promise.all(roots.map((root) => client.cancelQueries({ queryKey: [root] })));
  await Promise.all(roots.map((root) => client.invalidateQueries({ queryKey: [root] })));
}

export function invalidateTenantData(client: QueryClient): Promise<void> {
  return invalidateData(client, [queryKeys.tenantList]);
}

export async function invalidateMyNotifications(client: QueryClient): Promise<void> {
  const unread = { queryKey: [queryKeys.notificationUnread] };
  await client.cancelQueries(unread);
  await invalidateData(client, [queryKeys.myNotifications]);
  // 列表刷新成功时已有完整未读数，仅在列表未打开或刷新失败时单独查询角标。
  const list = client.getQueryCache().find({ queryKey: [queryKeys.myNotifications], exact: false, type: 'active' });
  if (list?.state.status !== 'success') await client.invalidateQueries(unread);
}

export function invalidateUserData(client: QueryClient): Promise<void> {
  return invalidateAccessData(client, [queryKeys.users, queryKeys.user, queryKeys.profile, queryKeys.files,
    queryKeys.roles, queryKeys.role, queryKeys.depts, queryKeys.directory, queryKeys.myDepts, queryKeys.myMenus]);
}

function refreshedData<T>(client: QueryClient, queryKey: readonly string[]): T | undefined {
  const state = client.getQueryState<T>(queryKey);
  return state?.status === 'success' && state.fetchStatus === 'idle' && !state.isInvalidated ? state.data : undefined;
}

async function invalidateAccessData(client: QueryClient, roots: string[]): Promise<void> {
  const { sessionVersion, departmentVersion, clearPermissions } = useAuthStore.getState();
  clearPermissions();
  await invalidateData(client, roots);
  // 同毫秒刷新且内容相同时，布局的 Effect 可能不会重跑。只恢复当前身份已完成刷新的权限。
  const current = useAuthStore.getState();
  if (sessionVersion !== current.sessionVersion || departmentVersion !== current.departmentVersion) return;
  const departments = refreshedData<DeptInfo[]>(client, [queryKeys.myDepts]);
  if (!departments || (current.selectedDeptId !== null && !departments.some(dept => dept.id === current.selectedDeptId))) return;
  const menus = refreshedData<MyMenusResp>(client, [queryKeys.myMenus]);
  if (!menus) return;
  const codes = menus.perm_codes === undefined ? refreshedData<string[]>(client, legacyPermCodesKey) : menus.perm_codes;
  if (codes && current.permCodes !== codes) current.setPermCodes(codes);
}

export function invalidateRoleData(client: QueryClient): Promise<void> {
  return invalidateAccessData(client, [queryKeys.roles, queryKeys.role, queryKeys.roleOptions, queryKeys.profile,
    queryKeys.directory, queryKeys.myDepts, queryKeys.myMenus]);
}

export function invalidateMenuData(client: QueryClient): Promise<void> {
  return invalidateAccessData(client, [queryKeys.menus, queryKeys.roleMenuOptions, queryKeys.roles, queryKeys.role,
    queryKeys.myMenus]);
}

export function invalidateAppData(client: QueryClient): Promise<void> {
  return invalidateData(client, [queryKeys.appUsers, queryKeys.appUser, queryKeys.appUserOptions, queryKeys.appSessions,
    queryKeys.appMemberships, queryKeys.appFeedback, queryKeys.files]);
}
