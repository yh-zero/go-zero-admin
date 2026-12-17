import { App } from 'antd';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { createExportTask } from '../api/export';
import { captureQueryIdentity, invalidateExportTasks } from '../utils/queryInvalidation';

export function useCreateExportTask() {
  const client = useQueryClient();
  const { message } = App.useApp();
  return useMutation({
    mutationFn: createExportTask,
    onMutate: captureQueryIdentity,
    onSuccess: async (_result, _params, identity) => {
      if (await invalidateExportTasks(client, identity)) void message.success('导出任务已创建，可在通知中心查看');
    },
  });
}
