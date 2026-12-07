import { apiGet, apiGetDownload, apiPost } from '../utils/request';
import type { CreateExportTaskReq, CreateExportTaskResp, ExportTaskInfo, ListExportTasksReq, PageResult } from './types';
export const createExportTask = (data: CreateExportTaskReq) => apiPost<CreateExportTaskResp>('/sys/export/tasks', data);
export const fetchExportTasks = (params: ListExportTasksReq) => apiGet<PageResult<ExportTaskInfo>>('/sys/export/tasks', params);
export const fetchExportTask = (id: number) => apiGet<{ task: ExportTaskInfo }>('/sys/export/tasks/' + id);
export const downloadExportTask = (id: number) => apiGetDownload('/sys/export/tasks/' + id + '/download');
