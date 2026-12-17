import { useState } from 'react';
import { Alert, App, Button, Descriptions, Form, Input, Modal } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createDevice, fetchDevice, updateDevice } from '../../api/device';
import type { CreateDeviceReq, DeviceInfo } from '../../api/device';
import { QueryState } from '../../components/QueryState';
import { useFormDraft } from '../../hooks/useFormDraft';
import { captureQueryIdentity, invalidateData, isCurrentIdentity } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';

export type DeviceTarget = { mode: 'create' } | { mode: 'detail' | 'update'; id: number };
interface Props { target: DeviceTarget; onClose: () => void }

export function DeviceDialog({ target, onClose }: Props) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<CreateDeviceReq>();
  const id = target.mode === 'create' ? undefined : target.id;
  const readOnly = target.mode === 'detail';
  const detail = useQuery({
    queryKey: [queryKeys.deviceDetail, id], queryFn: () => fetchDevice(id!),
    enabled: id !== undefined, staleTime: 0, refetchOnWindowFocus: false,
  });
  // 草稿始终对应首次展示的版本。发生冲突时，只有主动重新加载才更换版本。
  const [original, setOriginal] = useState<DeviceInfo>();
  if (!original && detail.isSuccess && !detail.isFetching) setOriginal(detail.data);
  const resetDraft = useFormDraft(form, { entityKey: id ?? 'new', values: readOnly ? undefined : original, open: !readOnly });
  const save = useMutation({
    onMutate: captureQueryIdentity,
    mutationFn: ({ name, asset_code }: CreateDeviceReq) => original
      ? updateDevice(original.id, { name: name.trim(), version: original.version })
      : createDevice({ name: name.trim(), asset_code: asset_code.trim() }),
    onSuccess: async (_result, _values, identity) => {
      await invalidateData(client, [queryKeys.deviceList, queryKeys.deviceDetail], { identity, staleOnly: [queryKeys.deviceDetail] });
      if (!isCurrentIdentity(identity)) return;
      void message.success(original ? '设备已更新' : '设备已创建');
      onClose();
    },
  });
  const conflict = save.error instanceof ApiError && save.error.code === 409;
  const blocked = readOnly || save.isPending || id !== undefined && (!original || detail.isFetching || detail.isError || conflict);
  async function reload() {
    const latest = await detail.refetch();
    if (!latest.isSuccess) return;
    setOriginal(latest.data);
    resetDraft(latest.data);
    save.reset();
  }
  function onFinish(values: CreateDeviceReq) {
    if (blocked) return;
    if (values.name.trim() === original?.name) { onClose(); return; }
    save.mutate(values);
  }
  return <Modal open title={readOnly ? '设备详情' : id === undefined ? '新增设备' : '编辑设备'}
    onCancel={() => { if (!save.isPending) onClose(); }} onOk={() => form.submit()}
    footer={readOnly ? null : undefined} okButtonProps={{ disabled: blocked }}
    cancelButtonProps={{ disabled: save.isPending }} confirmLoading={save.isPending} closable={!save.isPending}>
    {id !== undefined && <QueryState isPending={detail.isFetching} error={detail.error} onRetry={() => detail.refetch()} />}
    {readOnly && original && !detail.isError && <Descriptions bordered column={1} items={[
      { key: 'asset_code', label: '资产编号', children: original.asset_code },
      { key: 'name', label: '设备名称', children: original.name },
      { key: 'dept_id', label: '部门 ID', children: original.dept_id },
      { key: 'owner_id', label: '归属人 ID', children: original.owner_id },
      { key: 'version', label: '版本', children: original.version },
    ]} />}
    {conflict && (id === undefined ? <Alert type="warning" showIcon title="资产编号已使用，请更换编号。" />
      : <Alert type="warning" showIcon title="设备已被修改，当前草稿尚未保存"
        description="重新加载会丢弃草稿，请核对新版本后再编辑。"
        action={<Button loading={detail.isFetching} onClick={() => void reload()}>重新加载设备</Button>} />)}
    {!readOnly && <Form form={form} name="device-editor" layout="vertical" onFinish={onFinish} disabled={blocked}>
      <Form.Item name="asset_code" label="资产编号" rules={[{ required: true, whitespace: true, message: '请输入资产编号' }]}>
        <Input maxLength={64} disabled={blocked || id !== undefined} />
      </Form.Item>
      <Form.Item name="name" label="设备名称" rules={[{ required: true, whitespace: true, message: '请输入设备名称' }]}>
        <Input maxLength={128} />
      </Form.Item>
    </Form>}
  </Modal>;
}
