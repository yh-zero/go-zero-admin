import { matchQuery } from '@tanstack/react-query';
import type { QueryClient, QueryKey } from '@tanstack/react-query';
import type { DeptInfo, MyMenusResp } from '../api/types';
import { useAuthStore } from '../stores/auth';
import { legacyPermCodesKey, queryKeys } from './queryKeys';

interface QueryIdentity { sessionVersion: number; departmentVersion: number }

export function captureQueryIdentity(): QueryIdentity {
  const { sessionVersion, departmentVersion } = useAuthStore.getState();
  return { sessionVersion, departmentVersion };
}

function isCurrentIdentity(identity: QueryIdentity) {
  const current = useAuthStore.getState();
  return !current.isLoggingOut && identity.sessionVersion === current.sessionVersion
    && identity.departmentVersion === current.departmentVersion;
}

async function invalidateData(client: QueryClient, roots: string[], options?: { identity: QueryIdentity; staleOnly: QueryKey }): Promise<void> {
  // 无缓存的在途请求也必须取消，避免旧响应在写入后重新填入缓存。
  await Promise.all(roots.map((root) => client.cancelQueries({ queryKey: [root] })));
  if (options && !isCurrentIdentity(options.identity)) return;
  const refreshes = roots.map(root => client.invalidateQueries({
    queryKey: [root],
    predicate: options ? query => !matchQuery({ queryKey: options.staleOnly }, query) : undefined,
  }));
  if (options) refreshes.push(client.invalidateQueries({ queryKey: options.staleOnly, refetchType: 'none' }));
  await Promise.all(refreshes);
}

type DeptChange = { type: 'create' | 'update' } | { type: 'delete'; id: number };

export async function invalidateDeptData(client: QueryClient, identity: QueryIdentity, change: DeptChange): Promise<boolean> {
  if (!isCurrentIdentity(identity)) return false;
  const roots: string[] = [queryKeys.depts, queryKeys.myDepts, queryKeys.profile, queryKeys.users, queryKeys.directory];
  // 改名或移动也会影响用户详情的部门名称和可见范围。
  if (change.type === 'update') roots.push(queryKeys.user);
  // 已删除部门的成员表和即将关闭的负责人选择器仍挂载，只标记过期，避免重读。
  const staleOnly = change.type === 'delete'
    ? [queryKeys.users, 'dept-members', { dept_id: change.id }]
    : [queryKeys.users, 'dept-leader-options'];
  await invalidateData(client, roots, { identity, staleOnly });
  return isCurrentIdentity(identity);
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
