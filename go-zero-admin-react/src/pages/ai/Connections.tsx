import { useRef, useState } from 'react';
import { Alert, App, Badge, Button, Card, Checkbox, Form, Input, Modal, Popconfirm, Select, Space, Switch, Table, Tag } from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { createAiConnection, deleteAiConnection, updateAiConnection } from '../../api/ai';
import type { AiConnection, AiConnections, AiCreateConnectionReq } from '../../api/types';
import { captureQueryIdentity, invalidateAiConnections, isCurrentIdentity } from '../../utils/queryInvalidation';
import { ApiError } from '../../utils/response';
import { AppIcon } from './AiShared';
import { platforms, protocols } from './aiLabels';
import styles from './ai.module.css';

export const deploymentGuide = 'https://github.com/yh-zero/go-zero-admin/blob/main/ai_document/dev-guide.md#ai-与邮件';

interface EditorProps {
  data: AiConnections;
  connection?: AiConnection;
  onClose: () => void;
  onSaved: (name: string) => void;
}

export function ConnectionEditor({ data, connection, onClose, onSaved }: EditorProps) {
  const client = useQueryClient();
  const { message } = App.useApp();
  const [form] = Form.useForm<AiCreateConnectionReq>();
  const platform = Form.useWatch('platform', form) ?? connection?.platform ?? 'dify';
  const protocol = Form.useWatch('protocol', form) ?? connection?.protocol;
  const enabled = Form.useWatch('enabled', form) ?? connection?.enabled;
  const hasKey = Form.useWatch(values => !!values.api_key, form);
  const changesTarget = !!connection && (hasKey || protocol !== connection.protocol);
  const [uncertain, setUncertain] = useState(false);
  const submitting = useRef(false);
  const save = useMutation({
    networkMode: 'always', gcTime: 0,
    // 密钥只从当前表单读取，不能进入 Mutation 的变量、返回值或失败重试队列。
    mutationFn: async (identity: ReturnType<typeof captureQueryIdentity>) => {
      if (!isCurrentIdentity(identity)) return;
      const { name, base_url, protocol, platform, enabled, api_key } = form.getFieldsValue();
      form.resetFields(['api_key']);
      if (connection) {
        await updateAiConnection(connection.id, { version: connection.version, protocol, enabled, api_key: api_key || undefined });
      } else {
        await createAiConnection({ name: name.trim(), base_url, protocol, platform, enabled, api_key });
      }
      return name.trim();
    },
    onSuccess: async (name, identity) => {
      await invalidateAiConnections(client, identity);
      if (name && isCurrentIdentity(identity)) {
        message.success(connection ? '连接已更新' : '连接已添加');
        onSaved(name);
      }
    },
    onError: async (error, identity) => {
      if (!(error instanceof ApiError) || error.code === 409 || error.code >= 499) {
        setUncertain(true);
        await invalidateAiConnections(client, identity);
      }
    },
    onSettled: () => { submitting.current = false; },
  });
  const blocked = uncertain || !data.editable || (connection ? !changesTarget && enabled === connection.enabled : !data.allowed_bases.length);
  return <Modal open title={connection ? '编辑连接' : '新增连接'} onCancel={onClose} onOk={form.submit}
    confirmLoading={save.isPending} okButtonProps={{ disabled: blocked }} cancelButtonProps={{ disabled: save.isPending }}
    keyboard={!save.isPending} closable={!save.isPending} mask={{ closable: false }} okText="保存连接">
    <Form layout="vertical" form={form} disabled={save.isPending || uncertain}
      initialValues={connection ?? { platform: 'dify', protocol: 'dify', enabled: true }}
      onFinish={() => {
        if (blocked || submitting.current) return;
        submitting.current = true;
        save.mutate(captureQueryIdentity());
      }}>
      <div className={styles.fields}>
        <Form.Item name="platform" label="接入平台" rules={[{ required: true }]}>
          <Select disabled={!!connection} options={Object.entries(platforms).map(([value, label]) => ({ value, label }))}
            onChange={value => { form.resetFields(['api_key']); form.setFieldsValue({ protocol: value === 'dify' ? 'dify' : 'auto', base_url: undefined }); }} />
        </Form.Item>
        <Form.Item name="name" label="连接名称" rules={[{ required: true, whitespace: true, message: '请填写连接名称' }]}>
          <Input disabled={!!connection} placeholder="例如 财务助手" maxLength={64} />
        </Form.Item>
      </div>
      <Form.Item name="base_url" label="API 地址" extra="仅可选择运维允许的完整 API 前缀，保存后不可更改。"
        rules={[{ required: true, message: '请选择 API 地址' }]}>
        <Select disabled={!!connection} placeholder="选择平台地址" showSearch
          onChange={() => form.resetFields(['api_key'])} options={data.allowed_bases.map(value => ({ value, label: value }))} />
      </Form.Item>
      <Form.Item name="protocol" label="接口协议" hidden={platform === 'dify'}>
        <Select options={(['auto', 'v1', 'legacy'] as const).map(value => ({ value, label: protocols[value] }))} />
      </Form.Item>
      <Form.Item name="api_key" preserve={false} label={connection ? '更换 API Key' : 'API Key'}
        extra={platform === 'dify' ? '请使用目标应用的服务 API 密钥，每个应用对应一个连接。' : '请使用有权访问目标助手或数据集的 API 密钥。'}
        rules={[{ required: !connection, message: '请输入 API Key' }, {
          validator: (_, value) => !value || /^[!-~]{1,2048}$/.test(value) ? Promise.resolve()
            : Promise.reject(new Error('密钥仅支持可见 ASCII 字符，不能含空格，最多 2048 字')),
        }]}>
        <Input.Password autoComplete="new-password" placeholder={connection ? '留空保留原密钥' : '仅提交一次，不会回显'} visibilityToggle={false} />
      </Form.Item>
      <Form.Item name="enabled" label="启用连接" valuePropName="checked"><Switch /></Form.Item>
      {changesTarget && <>
        <Alert type="warning" showIcon title="更换密钥或协议可能改变接入的应用"
          description={platform === 'dify'
            ? '关联应用将停用，原角色授权、已同步的表单和固定值会清空，历史会话只读。请重新识别参数并填写固定值，核对后再授权和启用。'
            : '关联应用将停用，原角色授权会清空，历史会话只读。请核对后重新授权和启用。'} />
        <Form.Item name="confirmed" valuePropName="checked" preserve={false}
          rules={[{ validator: (_, checked) => checked ? Promise.resolve() : Promise.reject(new Error('请先确认变更影响')) }]}>
          <Checkbox>我已确认对关联应用的影响</Checkbox>
        </Form.Item>
      </>}
      {uncertain && <Alert type="warning" title="请关闭窗口并核对连接列表，再决定是否重新操作。" />}
    </Form>
  </Modal>;
}

interface PanelProps {
  data: AiConnections; canEdit: boolean; canDelete: boolean; refreshing: boolean; onRefresh: () => void;
}
export function Connections({ data, canEdit, canDelete, refreshing, onRefresh }: PanelProps) {
  const [editing, setEditing] = useState<AiConnection | 'new'>();
  const client = useQueryClient();
  const { message } = App.useApp();
  const change = useMutation({
    networkMode: 'always',
    onMutate: captureQueryIdentity,
    mutationFn: async ({ row, remove }: { row: AiConnection; remove?: boolean }) => {
      if (remove) return deleteAiConnection(row);
      return updateAiConnection(row.id, { enabled: !row.enabled, protocol: row.protocol, version: row.version });
    },
    onSuccess: (_, { remove, row }, identity) => {
      if (isCurrentIdentity(identity)) message.success(remove ? '连接已删除' : row.enabled ? '连接已停用' : '连接已启用');
    },
    onSettled: (_, _error, _args, identity) => identity && invalidateAiConnections(client, identity),
  });
  const busy = refreshing || change.isPending;
  const editable = canEdit && data.editable;
  return <Card className="data-card" title="连接列表" extra={<Space>
    <Button icon={<ReloadOutlined />} type="text" aria-label="刷新连接" loading={refreshing} onClick={onRefresh} />
    {editable && <Button type="primary" icon={<PlusOutlined />} disabled={busy || !data.allowed_bases.length}
      onClick={() => setEditing('new')}>新增连接</Button>}
  </Space>}>
    {(!data.editable || !data.allowed_bases.length) && <Alert type="info" showIcon title="尚未开放新增连接，请联系运维配置加密密钥和允许的 API 地址。"
      action={<a href={deploymentGuide} target="_blank" rel="noopener noreferrer">查看部署指南</a>} />}
    <Table<AiConnection> rowKey="name" dataSource={data.list} scroll={{ x: 900 }}
      pagination={{ pageSize: 20, hideOnSinglePage: true, showSizeChanger: false }}
      columns={[
        { title: '连接名称', key: 'name', width: 190, render: (_, row) =>
          <div className={styles.appName}><AppIcon app={row} />{row.name}</div> },
        { title: '平台', key: 'platform', width: 115, render: (_, row) => platforms[row.platform] },
        { title: 'API 地址', dataIndex: 'base_url', ellipsis: true },
        { title: '协议', key: 'protocol', width: 115, render: (_, row) => protocols[row.protocol] },
        { title: '状态', key: 'enabled', width: 100, render: (_, row) =>
          <Badge status={row.enabled ? 'success' : 'default'} text={row.enabled ? '已启用' : '已停用'} /> },
        { title: '操作', key: 'actions', fixed: 'right', width: 195, render: (_, row) =>
          !row.id || !data.editable || !(canEdit || canDelete) ? <Tag>{!row.id ? '配置文件 · 只读' : '只读'}</Tag> : <Space size={0}>
            {editable && <Button type="link" disabled={busy} size="small" onClick={() => setEditing(row)}>编辑</Button>}
            {editable && <Popconfirm title={(row.enabled ? '停用' : '启用') + '此连接？'} description="仅切换连接状态会保留应用授权。"
              onConfirm={() => !busy && change.mutate({ row })}>
              <Button type="link" disabled={busy} size="small">{row.enabled ? '停用' : '启用'}</Button>
            </Popconfirm>}
            {canDelete && <Popconfirm title="删除此连接？" description="仅可删除没有关联应用的连接。"
              onConfirm={() => !busy && change.mutate({ row, remove: true })}>
              <Button type="link" disabled={busy} size="small" danger>删除</Button>
            </Popconfirm>}
          </Space> },
      ]} />
    {editing && editable && <ConnectionEditor data={data} connection={editing === 'new' ? undefined : editing}
      onClose={() => setEditing(undefined)} onSaved={() => setEditing(undefined)} />}
  </Card>;
}
