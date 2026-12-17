import axios from 'axios';
import type { AxiosResponse, InternalAxiosRequestConfig } from 'axios';
import type { LoginResp, ProfileInfo } from '../api/types';
import { syncAuthFromStorage, useAuthStore } from '../stores/auth';
import { ApiError, decodeResponse } from './response';
import { clearSession, clearSessionLocked, withSessionLock } from './session';
import { requiredWritePermission } from './permissions';
import { trackRequest, releaseRequest, cancelPendingRequests } from './requestLifecycle';
import { queryClient } from './queryClient';
import { queryKeys } from './queryKeys';

let reportError: ((text: string) => void) | undefined;
type AuthRequestConfig = InternalAxiosRequestConfig & { authVersion?: number; departmentVersion?: number; authRetried?: boolean };
let refreshFlight: { version: number; promise: Promise<void> } | undefined;
const publicUrls = new Set(['/ping', '/sys/auth/captcha', '/sys/auth/login', '/sys/auth/refresh']);
const refreshUrl = '/sys/auth/refresh';
const logoutUrl = '/sys/auth/logout';
const reportedErrors = new WeakSet<ApiError>();
const usesDepartment = (url = '') => !publicUrls.has(url) && !url.startsWith('/sys/auth/') && url !== '/sys/dept/my';
export function setRequestErrorReporter(reporter?: (text: string) => void) { reportError = reporter; }
function assertCurrentSession(config?: Pick<AuthRequestConfig, 'authVersion' | 'departmentVersion'>) {
  // 响应和身份校验不能被普通读取节流，否则迟到401可能清除其他标签页的新会话。
  syncAuthFromStorage(true);
  const auth = useAuthStore.getState();
  if (config?.authVersion !== undefined && config.authVersion !== auth.sessionVersion) {
    throw new axios.CanceledError('会话已切换');
  }
  if (config?.departmentVersion !== undefined && config.departmentVersion !== auth.departmentVersion) {
    throw new axios.CanceledError('部门已切换');
  }
}
async function rejectRequest(error: ApiError, config?: AuthRequestConfig): Promise<never> {
  assertCurrentSession(config);
  if (config?.url === refreshUrl) throw error;
  if (error.code === 401 && config?.authVersion !== undefined && config.url !== logoutUrl) {
    const token = String(config.headers.get('Authorization') ?? '').replace(/^Bearer /, '');
    if (!await clearSession({ sessionVersion: config.authVersion, token: token || useAuthStore.getState().token })) {
      throw new axios.CanceledError('会话已更新');
    }
  }
  reportApiError(error);
  throw error;
}
function reportApiError(error: ApiError) {
  if (reportedErrors.has(error)) return;
  reportedErrors.add(error);
  reportError?.(error.message.slice(0, 300));
}
function checkWritePermission(method: string, url: string) {
  const required = requiredWritePermission(method, url);
  const auth = useAuthStore.getState();
  if (required && (!auth.permissionsReady || !auth.permCodes.includes(required))) {
    throw new ApiError(403, '操作权限未加载或已变化，请重新加载权限后重试');
  }
  if (required?.startsWith('ai:app:')) {
    const profile = queryClient.getQueryState<ProfileInfo>([queryKeys.profile]);
    if (profile?.status !== 'success' || profile.fetchStatus !== 'idle' || profile.isInvalidated || profile.data?.is_super_admin !== true) {
      throw new ApiError(403, '仅超级管理员可管理全局 AI 应用');
    }
  }
}
export const request = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/v1',
  timeout: 30_000,
});
request.interceptors.request.use(async (input) => {
  const config = input as AuthRequestConfig;
  const isPublic = publicUrls.has(config.url ?? '');
  const departmentScoped = usesDepartment(config.url);
  assertCurrentSession(config);
  let auth = useAuthStore.getState();
  if (auth.isLoggingOut && !isPublic && config.url !== logoutUrl) throw new axios.CanceledError('正在退出登录');
  if (!isPublic && auth.token) {
    config.authVersion ??= auth.sessionVersion;
    if (departmentScoped) config.departmentVersion ??= auth.departmentVersion;
    if (!config.authRetried && config.url !== logoutUrl && auth.expiresAt * 1000 <= Date.now() + 5000 && auth.refreshToken) {
      try { await refreshAccessToken(); }
      catch (error) { if (error instanceof ApiError) return rejectRequest(error, config); throw error; }
      assertCurrentSession(config);
      auth = useAuthStore.getState();
    }
  }
  checkWritePermission(config.method ?? 'get', config.url ?? '');
  if (auth.token && !isPublic) config.headers.Authorization = 'Bearer ' + auth.token;
  else config.headers.delete('Authorization');
  if (departmentScoped && auth.selectedDeptId !== null) config.headers['X-Dept-Id'] = String(auth.selectedDeptId);
  else config.headers.delete('X-Dept-Id');
  config.signal = trackRequest(config.signal instanceof AbortSignal ? config.signal : undefined);
  return config;
});
request.interceptors.response.use(async (response) => {
  releaseRequest(response.config.signal);
  const config = response.config as AuthRequestConfig;
  assertCurrentSession(config);
  try { response.data = decodeResponse(response.data); return response; }
  catch (error) {
    if (error instanceof ApiError) return handleFailure(error, config);
    throw error;
  }
}, async (error: unknown) => {
  if (axios.isAxiosError(error)) releaseRequest(error.config?.signal);
  if (error instanceof ApiError) return rejectRequest(error);
  if (axios.isCancel(error)) {
    // Axios 取消异常可能携带请求体和认证头，不让它们随错误进入 Mutation 缓存。
    if (axios.isAxiosError(error) && error.config) throw new axios.CanceledError('请求已取消');
    throw error;
  }
  if (!axios.isAxiosError(error)) return rejectRequest(new ApiError(500, '请求未完成，请重试'));
  const config = error.config as AuthRequestConfig | undefined;
  assertCurrentSession(config);
  const status = error.response?.status;
  if (status === 401) return handleFailure(new ApiError(401, '登录已过期，请重新登录'), config);
  const body = error.response?.data as unknown;
  // 网关可能直接返回 HTML。拒绝访问或资源已移除时，只有同码业务信封可以补充提示。
  const accessDeniedOrGone = status === 403 || status === 404 || status === 410;
  if (body && typeof body === 'object' && (!accessDeniedOrGone || 'code' in body && body.code === status)) {
    try { decodeResponse(body); } catch (businessError) {
      if (businessError instanceof ApiError) return handleFailure(businessError, config);
    }
  }
  const text = status === 403 ? '没有访问权限'
    : status ? '请求失败（HTTP ' + status + '）'
    : error.code === 'ECONNABORTED' ? '请求超时，请稍后重试' : '无法连接服务，请确认服务已启动';
  return rejectRequest(new ApiError(status ?? 500, text), config);
});

async function refreshAccessToken(): Promise<void> {
  syncAuthFromStorage(true);
  const auth = useAuthStore.getState();
  if (refreshFlight?.version === auth.sessionVersion) return refreshFlight.promise;
  if (!auth.refreshToken || auth.refreshExpiresAt * 1000 <= Date.now()) throw new ApiError(401, '登录已过期，请重新登录');
  const version = auth.sessionVersion;
  const promise = withSessionLock(() => rotateSession(auth), true).finally(() => {
    if (refreshFlight?.promise === promise) refreshFlight = undefined;
  });
  // 附加处理器标记该拒绝已被消化，避免无人 await 时的未处理拒绝；原 promise 仍照常 reject 给调用方。
  void promise.catch(() => undefined);
  refreshFlight = { version, promise };
  return promise;
}

async function rotateSession(expected: ReturnType<typeof useAuthStore.getState>): Promise<void> {
  if (!navigator.locks) throw new ApiError(503, '当前浏览器无法安全刷新会话，请使用 HTTPS 或本机地址');
  syncAuthFromStorage(true);
  const auth = useAuthStore.getState();
  if (auth.sessionVersion !== expected.sessionVersion || auth.sessionId !== expected.sessionId) throw new axios.CanceledError('会话已切换');
  if (auth.refreshToken !== expected.refreshToken && auth.expiresAt * 1000 > Date.now() + 5000) return;
  if (!auth.refreshToken || auth.refreshExpiresAt * 1000 <= Date.now()) throw new ApiError(401, '登录已过期，请重新登录');
  const { data } = await request.post<LoginResp>(refreshUrl, { refresh_token: auth.refreshToken });
  syncAuthFromStorage(true);
  if (useAuthStore.getState().sessionVersion !== auth.sessionVersion) throw new axios.CanceledError('会话已切换');
  if (!data.access_token || !data.refresh_token || data.session_id !== auth.sessionId) throw new ApiError(401, '登录会话已失效，请重新登录');
  useAuthStore.getState().refreshSession(data, auth.sessionVersion);
}

async function handleFailure(error: ApiError, config?: AuthRequestConfig): Promise<AxiosResponse> {
  assertCurrentSession(config);
  if (error.code !== 401 || !config || config.authRetried || config.authVersion === undefined || config.url === logoutUrl) {
    return rejectRequest(error, config);
  }
  const auth = useAuthStore.getState();
  if (auth.isLoggingOut) throw new axios.CanceledError('正在退出登录');
  const sentToken = String(config.headers.get('Authorization') ?? '').replace(/^Bearer /, '');
  try {
    if (sentToken === auth.token) await refreshAccessToken();
    assertCurrentSession(config);
  } catch (refreshError) {
    if (refreshError instanceof ApiError) return rejectRequest(refreshError, config);
    throw refreshError;
  }
  // 连接密钥和多步接入操作只提交一次，凭证刷新后由用户核对状态。
  if (config.url?.startsWith('/sys/ai/') && config.method !== 'get') {
    return rejectRequest(new ApiError(409, '会话已更新，请核对操作结果后再继续'), config);
  }
  config.authRetried = true;
  return request(config);
}

export async function logoutSession(allDevices = false): Promise<void> {
  syncAuthFromStorage(true);
  const auth = useAuthStore.getState();
  if (auth.isLoggingOut) return;
  auth.beginLogout();
  const version = auth.sessionVersion;
  try {
    // 等待已发出的轮换完成，再撤销同一会话，避免退出与刷新互相覆盖。
    if (refreshFlight?.version === version) await refreshFlight.promise;
    await withSessionLock(async () => {
      syncAuthFromStorage(true);
      const current = useAuthStore.getState();
      if (current.sessionVersion !== version) return;
      try {
        if (current.token && current.expiresAt * 1000 <= Date.now() + 5000) await rotateSession(current);
        if (current.token) await request.post(logoutUrl, { all_devices: allDevices });
      } finally {
        syncAuthFromStorage(true);
        clearSessionLocked({ sessionVersion: version, sessionId: auth.sessionId });
      }
    });
  } catch (error) {
    if (error instanceof ApiError) reportApiError(error);
    throw error;
  } finally {
    syncAuthFromStorage(true);
    await clearSession({ sessionVersion: version, sessionId: auth.sessionId });
  }
}

export async function switchDepartment(id: number | null): Promise<void> {
  const auth = useAuthStore.getState();
  if (auth.isLoggingOut || !auth.token || auth.selectedDeptId === id) return;
  const version = auth.sessionVersion;
  // 部门切换不会撤销账号会话；先完成刷新，避免取消已被服务端消费的刷新令牌。
  if (refreshFlight?.version === version) {
    try { await refreshFlight.promise; }
    catch (error) { if (error instanceof ApiError) reportApiError(error); throw error; }
  }
  if (useAuthStore.getState().sessionVersion !== version || useAuthStore.getState().isLoggingOut) return;
  cancelPendingRequests();
  void queryClient.cancelQueries();
  queryClient.clear();
  useAuthStore.getState().setDepartment(id);
}
function requestContext(url: string) {
  syncAuthFromStorage();
  const auth = useAuthStore.getState();
  if (!auth.token || publicUrls.has(url)) return { url };
  return { url, authVersion: auth.sessionVersion, departmentVersion: usesDepartment(url) ? auth.departmentVersion : undefined };
}
export async function apiGet<T>(url: string, params?: object, options?: { signal?: AbortSignal }): Promise<T> {
  return (await request.get<T>(url, { ...requestContext(url), params, signal: options?.signal })).data;
}
export async function apiPost<T = void>(url: string, data?: unknown, options?: { timeout?: number }): Promise<T> {
  return (await request.post<T>(url, data, { ...requestContext(url), timeout: options?.timeout })).data;
}
export async function apiPostForm<T>(url: string, data: FormData, options?: { timeout?: number }): Promise<T> {
  return (await request.post<T>(url, data, { ...requestContext(url), timeout: options?.timeout })).data;
}
export async function apiPostDownload(url: string, data?: unknown): Promise<Blob> {
  try {
    return await downloadCSV(url, 'POST', data);
  } catch (error) {
    if (error instanceof ApiError) reportApiError(error);
    throw error;
  }
}
export function apiGetDownload(url: string): Promise<Blob> {
  return downloadCSV(url, 'GET');
}

// CSV 成功和 JSON 业务错误都可能是 HTTP 200，文件读取结束后仍需核对原身份。
async function downloadCSV(url: string, method: 'GET' | 'POST', data?: unknown): Promise<Blob> {
  const identity = requestContext(url);
  const headers = await prepareStreamHeaders(url);
  assertCurrentSession(identity);
  checkWritePermission(method, url);
  headers.Accept = 'text/csv';
  const response = await fetch((import.meta.env.VITE_API_BASE_URL || '/v1') + url, {
    method, headers, body: method === 'POST' ? JSON.stringify(data ?? {}) : undefined,
  });
  assertCurrentSession(identity);
  if (!response.ok || response.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase() !== 'text/csv') {
    let failure = new ApiError(response.status, response.ok ? '下载响应不是 CSV 文件' : '下载失败（HTTP ' + response.status + '）');
    try { decodeResponse(await response.json()); }
    catch (error) { if (error instanceof ApiError) failure = error; }
    assertCurrentSession(identity);
    throw failure;
  }
  const file = await response.blob();
  assertCurrentSession(identity);
  return file;
}
export async function apiPut<T = void>(url: string, data?: unknown, options?: { timeout?: number }): Promise<T> {
  return (await request.put<T>(url, data, { ...requestContext(url), timeout: options?.timeout })).data;
}
export async function apiDelete<T = void>(url: string, data?: unknown): Promise<T> {
  return (await request.delete<T>(url, { ...requestContext(url), data })).data;
}

// 流式请求（fetch/SSE 不经 axios）复用同套会话语义：过期先刷新，返回鉴权与部门头。
// 流中途 401 不重试，直接失败；调用方负责权限码预检。
export async function prepareStreamHeaders(url: string): Promise<Record<string, string>> {
  syncAuthFromStorage(true);
  let auth = useAuthStore.getState();
  if (!auth.token) throw new ApiError(401, '登录已过期，请重新登录');
  if (auth.isLoggingOut) throw new ApiError(401, '正在退出登录');
  if (auth.expiresAt * 1000 <= Date.now() + 5000 && auth.refreshToken) {
    await refreshAccessToken();
    auth = useAuthStore.getState();
  }
  const headers: Record<string, string> = {
    Authorization: 'Bearer ' + auth.token,
    Accept: 'text/event-stream',
    'Content-Type': 'application/json',
  };
  if (usesDepartment(url) && auth.selectedDeptId !== null) headers['X-Dept-Id'] = String(auth.selectedDeptId);
  return headers;
}
