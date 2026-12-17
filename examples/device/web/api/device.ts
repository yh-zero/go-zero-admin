import { apiDelete, apiGet, apiPost, apiPostDownload, apiPut } from '../utils/request';
import type { PageParams, PageResult } from './types';

export interface DeviceInfo {
  id: number;
  asset_code: string;
  name: string;
  dept_id: number;
  owner_id: number;
  version: number;
}
export interface GetDeviceListReq extends PageParams { keyword?: string }
export type CreateDeviceReq = Pick<DeviceInfo, 'asset_code' | 'name'>;
export type UpdateDeviceReq = Pick<DeviceInfo, 'name' | 'version'>;

export const fetchDevices = (params: GetDeviceListReq) => apiGet<PageResult<DeviceInfo>>('/sys/device/list', params);
export async function fetchDevice(id: number) {
  const { device } = await apiGet<{ device: DeviceInfo }>(`/sys/device/${id}`);
  if (device?.id !== id || !Number.isSafeInteger(device.version) || device.version < 1 || !device.asset_code || !device.name) {
    throw new Error('设备详情不完整，请重新加载。');
  }
  return device;
}
export const createDevice = (data: CreateDeviceReq) => apiPost('/sys/device/create', data);
export const updateDevice = (id: number, data: UpdateDeviceReq) => apiPut(`/sys/device/${id}`, data);
export const deleteDevice = ({ id, version }: DeviceInfo) => apiDelete(`/sys/device/${id}/${version}`);
export const exportDevices = (keyword?: string) => apiPostDownload('/sys/device/export', { keyword });
