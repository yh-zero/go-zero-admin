import { useState } from 'react';
import { Alert, App, Button, Col, Form, Input, Modal, Row, Select } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createDict, fetchDictByCode, updateDict, type DictTarget } from '../../api/dict';
import type { CreateDictReq, DictInfo, UpdateDictReq } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { useFormDraft } from '../../hooks/useFormDraft';
import { statusOptions } from '../../utils/formOptions';
import { DictItemsFields } from './DictItemsFields';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';
import { buildDictEditPatch } from '../../utils/resourceEditPatch';
import { captureQueryIdentity, invalidateDictData } from '../../utils/queryInvalidation';

interface DictFormProps { target: DictTarget | null; onClose: () => void }
const defaults: CreateDictReq = { name: '', code: '', items: [], description: '', status: 1 };

export function DictForm({ target, onClose }: DictFormProps) {
  const [form] = Form.useForm<CreateDictReq>();
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const detail = useQuery({
    queryKey: [queryKeys.dicts, 'detail', target], queryFn: () => fetchDictByCode(target!),
    enabled: target !== null, refetchOnWindowFocus: false, staleTime: 0,
  });
  const [original, setOriginal] = useState<DictInfo>();
  if (!original && detail.isSuccess && !detail.isFetching) setOriginal(detail.data);
  const resetDraft = useFormDraft(form, { entityKey: target?.id ?? 'new', values: target === null ? defaults : original });
  const save = useMutation({
    onMutate: captureQueryIdentity,
    mutationFn: (change: { create: CreateDictReq } | { id: number; patch: UpdateDictReq }) =>
      'create' in change ? createDict(change.create) : updateDict(change.id, change.patch),
    onSuccess: async (_result, _change, identity) => {
      if (!await invalidateDictData(queryClient, identity)) return;
      message.success(target === null ? '字典已创建' : '字典已更新');
      onClose();
    },
  });
  const loading = target !== null && detail.isFetching;
  const conflict = save.error instanceof ApiError && save.error.code === 409 && target !== null;
  const blocked = target !== null && (!original || detail.isError || conflict);
  async function reloadDict() {
    const latest = await detail.refetch();
    if (!latest.isSuccess || latest.data.id !== original?.id) return;
    setOriginal(latest.data);
    resetDraft(latest.data);
    save.reset();
  }
  function onFinish(values: CreateDictReq) {
    if (blocked || loading || save.isPending) return;
    const data = { ...values, items: values.items?.map(item => ({ ...item, sort: item.sort ?? 0 })) };
    if (target === null) {
      save.mutate({ create: { ...defaults, ...data, items: data.items ?? [] } });
      return;
    }
    if (!original) return;
    const patch = buildDictEditPatch(original, data);
    if (!patch.expected_values) { onClose(); return; }
    save.mutate({ id: original.id, patch });
  }
  return <Modal title={target === null ? '新增字典' : '编辑字典'} open width={800}
    onCancel={() => { if (!save.isPending) onClose(); }} onOk={() => form.submit()}
    confirmLoading={save.isPending} okButtonProps={{ disabled: blocked || loading }}
    cancelButtonProps={{ disabled: save.isPending }} closable={!save.isPending} mask={{ closable: !save.isPending }} destroyOnHidden>
    {target !== null && <QueryState isPending={loading} error={detail.error} onRetry={() => { void detail.refetch(); }} />}
    {conflict && <Alert type="warning" showIcon title="字典已被其他管理员修改"
      description="本次修改未保存。重新加载会丢弃当前草稿，请核对最新字典后再编辑。"
      action={<Button loading={loading} onClick={() => void reloadDict()}>重新加载字典</Button>} />}
    <Form name="dict-editor" form={form} layout="vertical" initialValues={defaults} disabled={save.isPending || blocked || loading}
      onFinish={onFinish}>
      <Row gutter={16}>
        <Col xs={24} sm={12}><Form.Item name="name" label="字典名称" rules={[{ required: true, whitespace: true, message: '请输入字典名称' }]}><Input maxLength={64} /></Form.Item></Col>
        <Col xs={24} sm={12}><Form.Item name="code" label="字典编码" rules={[{ required: true, whitespace: true, message: '请输入字典编码' }]}><Input maxLength={64} /></Form.Item></Col>
        <Col xs={24} sm={12}><Form.Item name="status" label="状态"><Select options={statusOptions} /></Form.Item></Col>
        <Col span={24}><Form.Item name="description" label="描述"><Input.TextArea maxLength={512} showCount rows={2} /></Form.Item></Col>
      </Row>
      <DictItemsFields />
    </Form>
  </Modal>;
}
