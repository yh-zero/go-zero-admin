import { matchQuery } from '@tanstack/react-query';
import type { QueryClient, QueryKey } from '@tanstack/react-query';
import type { MyDeptInfo, MyMenusResp } from '../api/types';
import { useAuthStore } from '../stores/auth';
import { legacyPermCodesKey, queryKeys } from './queryKeys';

interface QueryIdentity { sessionVersion: number; departmentVersion: number }

export function captureQueryIdentity(): QueryIdentity {
  const { sessionVersion, departmentVersion } = useAuthStore.getState();
  return { sessionVersion, departmentVersion };
}

export function isCurrentIdentity(identity: QueryIdentity) {
  const current = useAuthStore.getState();
  return !current.isLoggingOut && identity.sessionVersion === current.sessionVersion
    && identity.departmentVersion === current.departmentVersion;
}

export async function invalidateData(client: QueryClient, roots: string[], options?: { identity: QueryIdentity; staleOnly?: QueryKey }): Promise<void> {
  if (options && !isCurrentIdentity(options.identity)) return;
  // 无缓存的在途请求也必须取消，避免旧响应在写入后重新填入缓存。
  await Promise.all(roots.map((root) => client.cancelQueries({ queryKey: [root] })));
  if (options && !isCurrentIdentity(options.identity)) return;
  const staleOnly = options?.staleOnly;
  const refreshes = roots.map(root => client.invalidateQueries({
    queryKey: [root],
    predicate: staleOnly ? query => !matchQuery({ queryKey: staleOnly }, query) : undefined,
  }));
  if (staleOnly) refreshes.push(client.invalidateQueries({ queryKey: staleOnly, refetchType: 'none' }));
  await Promise.all(refreshes);
}

type DeptChange = { type: 'create' | 'update' } | { type: 'delete'; id: number };

export async function invalidateDeptData(client: QueryClient, identity: QueryIdentity, change: DeptChange): Promise<boolean> {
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

export async function invalidateDictData(client: QueryClient, identity: QueryIdentity): Promise<boolean> {
  // 字典编码可能已改变，避免用旧编码重读即将关闭的详情。
  await invalidateData(client, [queryKeys.dicts], { identity, staleOnly: [queryKeys.dicts, 'detail'] });
  return isCurrentIdentity(identity);
}

export async function invalidateExportTasks(client: QueryClient, identity: QueryIdentity): Promise<boolean> {
  await invalidateData(client, [queryKeys.exportTasks], { identity });
  return isCurrentIdentity(identity);
}

export async function invalidateNotifications(client: QueryClient): Promise<void> {
  await Promise.all([invalidateMyNotifications(client), invalidateData(client, [queryKeys.adminNotifications])]);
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

async function invalidateAccessData(client: QueryClient, roots: string[], identity = captureQueryIdentity()): Promise<void> {
  if (!isCurrentIdentity(identity)) return;
  useAuthStore.getState().clearPermissions();
  await invalidateData(client, roots, { identity });
  // 同毫秒刷新且内容相同时，布局的 Effect 可能不会重跑。只恢复当前身份已完成刷新的权限。
  const current = useAuthStore.getState();
  if (!isCurrentIdentity(identity)) return;
  const departments = refreshedData<MyDeptInfo[]>(client, [queryKeys.myDepts]);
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

export async function invalidateMenuData(client: QueryClient, identity: QueryIdentity): Promise<boolean> {
  await invalidateAccessData(client, [queryKeys.menus, queryKeys.roleMenuOptions, queryKeys.roles, queryKeys.role,
    queryKeys.myMenus], identity);
  return isCurrentIdentity(identity);
}

export function invalidateAppData(client: QueryClient): Promise<void> {
  return invalidateData(client, [queryKeys.appUsers, queryKeys.appUser, queryKeys.appUserOptions, queryKeys.appSessions,
    queryKeys.appMemberships, queryKeys.appFeedback, queryKeys.files]);
}

export function invalidateAiApps(client: QueryClient, identity: QueryIdentity) {
  return invalidateData(client, [
    queryKeys.aiApps, queryKeys.aiOptions, queryKeys.aiDiagnosis, queryKeys.aiWorkspace, queryKeys.aiThreads, queryKeys.aiMessages, queryKeys.aiCalls,
  ], { identity });
}

export function invalidateAiConnections(client: QueryClient, identity: QueryIdentity) {
  return Promise.all([
    invalidateAiApps(client, identity),
    invalidateData(client, [queryKeys.aiConnections, queryKeys.aiResources], { identity, staleOnly: [queryKeys.aiResources] }),
  ]);
}
