import { useState } from 'react';
import { Alert, App, Button, Form, Modal } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createRole, fetchRole, updateRole } from '../../api/role';
import type { CreateRoleReq, RoleInfo, UpdateRoleReq } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { useFormDraft } from '../../hooks/useFormDraft';
import { invalidateRoleData } from '../../utils/queryInvalidation';
import { RoleFormFields } from './RoleFormFields';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';
import { buildRoleEditPatch } from './roleEditPatch';

interface Props { id?: number; onClose: () => void }
const defaults = { description: '', data_scope: 'SELF', read_data_scope: 'INHERIT', write_data_scope: 'INHERIT', export_data_scope: 'INHERIT', sort: 0, status: 1 };

export function RoleEditor({ id, onClose }: Props) {
  const [form] = Form.useForm<CreateRoleReq>();
  const { message } = App.useApp();
  const client = useQueryClient();
  const role = useQuery({ queryKey: [queryKeys.role, id], queryFn: () => fetchRole(id!), enabled: id !== undefined });
  const [original, setOriginal] = useState<RoleInfo>();
  if (!original && role.isSuccess && !role.isFetching && role.data.id === id) setOriginal(role.data);
  const resetDraft = useFormDraft(form, { entityKey: id ?? 'new', values: id === undefined ? defaults : original });
  const save = useMutation({
    mutationFn: (change: { create: CreateRoleReq } | { id: number; patch: UpdateRoleReq }) =>
      'create' in change ? createRole(change.create) : updateRole(change.id, change.patch),
    onSuccess: async () => {
      await invalidateRoleData(client);
      message.success(id === undefined ? '角色已创建' : '角色已更新');
      onClose();
    },
  });
  const conflict = save.error instanceof ApiError && save.error.code === 409;
  const unavailable = id !== undefined && (!original || role.isError || role.isFetching || conflict);
  async function reloadRole() {
    const latest = await role.refetch();
    if (!latest.isSuccess || latest.data.id !== id) return;
    setOriginal(latest.data);
    resetDraft(latest.data);
    save.reset();
  }
  function onFinish(values: CreateRoleReq) {
    if (unavailable || save.isPending) return;
    if (id === undefined) { save.mutate({ create: values }); return; }
    if (!original) return;
    const patch = buildRoleEditPatch(original, values);
    if (!Object.keys(patch).length) { onClose(); return; }
    save.mutate({ id, patch });
  }
  return <Modal open width={680} title={id === undefined ? '新增角色' : '编辑角色'} onCancel={onClose} onOk={() => form.submit()} okText="保存"
    confirmLoading={save.isPending} okButtonProps={{ disabled: unavailable }} cancelButtonProps={{ disabled: save.isPending }}
    closable={!save.isPending} mask={{ closable: !save.isPending }}>
    {id !== undefined && <QueryState isPending={role.isPending} error={role.error} onRetry={() => void role.refetch()} />}
    {conflict && <Alert type="warning" showIcon title="角色数据范围已变更"
      description="本次修改未保存。重新加载会丢弃当前草稿，请核对最新数据范围后再编辑。"
      action={<Button loading={role.isFetching} onClick={() => void reloadRole()}>重新加载角色</Button>} />}
    <Form name="role-editor" className="editor-grid" form={form} layout="vertical" disabled={unavailable || save.isPending} onFinish={onFinish}
      initialValues={defaults}>
      <RoleFormFields editing={id !== undefined} />
    </Form>
  </Modal>;
}
