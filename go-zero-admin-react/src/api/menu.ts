import { apiDelete, apiGet, apiPost, apiPut } from '../utils/request';
import type { CreateMenuReq, GetMenuListReq, GetMenuTreeReq, ListResult, MenuInfo, PageResult, UpdateMenuReq } from './types';

export const fetchMenus = (params: GetMenuListReq) => apiGet<PageResult<MenuInfo>>('/sys/menu/list', params);
export const fetchMenuTree = (params: GetMenuTreeReq = {}) => apiGet<ListResult<MenuInfo>>('/sys/menu/tree', params);
export async function fetchMenu(id: number) {
  const result = await apiGet<{ menu: MenuInfo & { api_ids: number[] } }>(`/sys/menu/${id}`);
  if (result.menu?.id !== id || !Array.isArray(result.menu.api_ids)) throw new Error('菜单详情或关联 API 未完整加载，请重新获取详情。');
  return result.menu;
}
export const createMenu = (data: CreateMenuReq) => apiPost('/sys/menu/create', data);
export const updateMenu = (id: number, data: UpdateMenuReq) => apiPut(`/sys/menu/${id}`, data);
export const deleteMenu = (id: number) => apiDelete(`/sys/menu/${id}`);
