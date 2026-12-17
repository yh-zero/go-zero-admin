import { useRef, useState } from 'react';
import { Alert, App, Form, Input, Modal, Select, Switch } from 'antd';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { grantAiRoles, saveAiApp } from '../../api/ai';
import type { AiManagedApp, AiOptions, AiSaveAppReq } from '../../api/types';
import { captureQueryIdentity, invalidateAiApps, isCurrentIdentity } from '../../utils/queryInvalidation';
import { ApiError } from '../../utils/response';
import { kinds, platforms } from './aiLabels';

export type AppEditorTarget = { mode: 'new' } | { mode: 'edit' | 'grant'; app: AiManagedApp };
interface EditorProps { target: AppEditorTarget; options: AiOptions; onClose: () => void }
interface Fields extends AiSaveAppReq { role_ids?: number[] }

export function AppEditor({ target, options, onClose }: EditorProps) {
  const app = target.mode !== 'new' ? target.app : undefined;
  const grant = target.mode === 'grant';
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<Fields>();
  const submitting = useRef(false);
  const [uncertain, setUncertain] = useState(false);
  const name = Form.useWatch('connection_name', form);
  const kind = Form.useWatch('kind', form);
  const selected = Form.useWatch('role_ids', form);
  const connection = options.connections.find(c => c.name === (name ?? app?.connection_name));
  const ragflow = connection?.platform === 'ragflow';
  const action = useMutation({
    networkMode: 'always',
    onMutate: captureQueryIdentity,
    mutationFn: async (values: Fields) => {
      if (target.mode === 'grant') return grantAiRoles(target.app, values.role_ids ?? []);
      await saveAiApp({
        name: values.name.trim(), version: app?.version ?? 0, kind: values.kind, enabled: values.enabled,
        connection_name: values.connection_name, external_id: ragflow ? values.external_id.trim() : '',
      }, app?.id);
    },
    onSuccess: async (_, _fields, identity) => {
      await invalidateAiApps(client, identity);
      if (isCurrentIdentity(identity)) {
        message.success(grant ? '授权已更新' : app ? '应用已保存' : '已创建应用，请为使用者授权');
        onClose();
      }
    },
    onError: async (error, _fields, identity) => {
      // 冲突或结果未知须先核对当前列表，尤其不能重放新建请求。
      if (identity && isCurrentIdentity(identity) && (!(error instanceof ApiError) || error.code === 409 || error.code >= 499)) {
        setUncertain(true);
        await invalidateAiApps(client, identity);
      }
    },
    onSettled: () => { submitting.current = false; },
  });
  const roleIds = new Set(options.roles.map(role => role.id));
  const missingRoles = grant && (selected ?? app?.role_ids ?? []).some((id: number) => !roleIds.has(id));
  return <Modal title={grant ? '授权 · ' + app?.name : app ? '编辑应用' : '新增应用'} open
    onCancel={onClose} onOk={form.submit} okText="保存" cancelText="取消"
    mask={{ closable: false }} keyboard={!action.isPending} closable={!action.isPending}
    confirmLoading={action.isPending} cancelButtonProps={{ disabled: action.isPending }}
    okButtonProps={{ disabled: uncertain || (!grant && !connection) || missingRoles }}>
    <Form<Fields> form={form} layout="vertical" initialValues={app ?? { kind: 'chat', enabled: false }}
      onFinish={values => {
        if (submitting.current || uncertain || (!grant && !connection) || missingRoles) return;
        if (app) {
          const changed = grant
            ? values.role_ids?.length !== app.role_ids.length || values.role_ids?.some(id => !app.role_ids.includes(id))
            : values.name.trim() !== app.name || values.connection_name !== app.connection_name
              || values.kind !== app.kind || values.enabled !== app.enabled || (values.external_id ?? '').trim() !== app.external_id;
          if (!changed) { onClose(); return; }
        }
        submitting.current = true;
        action.mutate(values);
      }}>
      {grant ? <>
        <Form.Item name="role_ids" label="授权角色" extra="清空选择后仅超级管理员可用。授权角色还需拥有 AI 工作台权限。">
          <Select mode="multiple" maxCount={500} placeholder="选择角色" allowClear showSearch={{ optionFilterProp: 'label' }}
            options={options.roles.map(role => ({ value: role.id, label: role.name }))} />
        </Form.Item>
        {missingRoles && <Alert type="warning" title="部分已授权角色不可用，请先移除这些角色或刷新后核对。" />}
      </> : <>
        <Form.Item><Alert type="info" showIcon title={app ? '切换接入连接、应用类型或外部 ID 后，原角色授权将清空，请重新授权。' : '新应用仅超级管理员可用。创建后可为角色授权。'} /></Form.Item>
        <Form.Item name="name" label="应用名称" rules={[{ required: true, whitespace: true, message: '请输入应用名称' }]}>
          <Input maxLength={80} allowClear placeholder="例如 企业知识助手" />
        </Form.Item>
        <Form.Item name="connection_name" label="接入连接" rules={[{ required: true, message: '请选择连接' }]}
          extra={!options.connections.length ? '暂无可用连接，请先在服务端配置 Dify 或 RAGFlow 连接。' : '连接和密钥由服务端管理。'}>
          <Select placeholder="选择已配置的连接" options={options.connections.map(c => ({
            value: c.name, label: platforms[c.platform] + ' · ' + c.name,
          }))} onChange={() => form.setFieldsValue({ external_id: '', kind: 'chat' })} />
        </Form.Item>
        <Form.Item name="kind" label="应用类型" rules={[{ required: true }]}>
          <Select disabled={!connection} onChange={() => form.setFieldValue('external_id', '')}
            options={(ragflow ? ['chat', 'retrieval'] as const : ['chat', 'workflow'] as const).map(k => ({ value: k, label: kinds[k] }))} />
        </Form.Item>
        {ragflow && <Form.Item name="external_id" label={kind === 'retrieval' ? '数据集 ID' : '对话助手 ID'}
          rules={[{ required: true, pattern: /^[A-Za-z0-9_-]{1,128}$/, message: '请输入有效的 RAGFlow 标识' }]}>
          <Input maxLength={128} placeholder="填写 RAGFlow 中的 ID" />
        </Form.Item>}
        <Form.Item name="enabled" valuePropName="checked" label="启用应用">
          <Switch checkedChildren="已启用" unCheckedChildren="已停用" />
        </Form.Item>
      </>}
      {uncertain && <Alert type="warning" showIcon title="请关闭窗口并核对最新应用列表，再决定是否重新操作。" />}
    </Form>
  </Modal>;
}
