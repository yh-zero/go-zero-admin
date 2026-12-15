import { apiDelete, apiGet, apiPost, logoutSession } from '../utils/request';
import type { CaptchaResp, DeviceSession, GetSecurityEventsReq, LoginReq, LoginResp, MyMenusResp, ListResult, SecurityEventsResp } from './types';
export const fetchCaptcha = () => apiGet<CaptchaResp>('/sys/auth/captcha');
export const login = (values: LoginReq) => apiPost<LoginResp>('/sys/auth/login', values);
export const logout = (allDevices = false) => logoutSession(allDevices);
export const fetchDeviceSessions = async (): Promise<DeviceSession[]> => (await apiGet<ListResult<DeviceSession>>('/sys/auth/sessions')).list ?? [];
export const revokeDeviceSession = (id: string) => apiDelete('/sys/auth/sessions/' + encodeURIComponent(id));
export const fetchSecurityEvents = (params: GetSecurityEventsReq = {}) => apiGet<SecurityEventsResp>('/sys/auth/security-events', params);
export async function fetchMyMenus(): Promise<MyMenusResp> {
  const menus = await apiGet<MyMenusResp>('/sys/menu/my');
  return { list: menus.list ?? [], perm_codes: menus.perm_codes };
}
export const fetchMyPermCodes = async (): Promise<string[]> => (await apiGet<{ codes: string[] }>('/sys/menu/my/perm-codes')).codes ?? [];
