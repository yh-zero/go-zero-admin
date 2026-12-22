import { useState } from 'react';
import { Alert, App, Badge, Button, Card, Dropdown, Form, Grid, Input, Modal, Popconfirm, Segmented, Select, Space, Table, Tag, Typography } from 'antd';
import { AppstoreOutlined, MoreOutlined, PlusOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { deleteAiApp, fetchAiApps, fetchAiConnections, fetchAiOptions, saveAiApp, testAiApp } from '../../api/ai';
import { fetchProfile } from '../../api/profile';
import type { AiManagedApp, AiAppsQuery, AiOption } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { usePagedQuery } from '../../hooks/usePagedQuery';
import { useTablePagination } from '../../hooks/useTablePagination';
import { useAuthStore } from '../../stores/auth';
import { queryKeys } from '../../utils/queryKeys';
import { captureQueryIdentity, invalidateAiApps, isCurrentIdentity } from '../../utils/queryInvalidation';
import { AiAccess, AppIcon, Heading } from './AiShared';
import { kinds, platforms } from './aiLabels';
import { AppEditor, type AppEditorTarget } from './AppEditor';
import { AppWizard } from './AppWizard';
import { AppDiagnosis } from './AppDiagnosis';
import { Connections, deploymentGuide } from './Connections';
import styles from './ai.module.css';

type RowAction = { action: 'delete' | 'toggle' | 'test'; app: AiManagedApp };

export default function AiApps() {
  return <AiAccess code="ai:app:list"><Applications /></AiAccess>;
}

function Applications() {
  const mobile = Grid.useBreakpoint().md === false;
  const [filters, setFilters] = useState<AiAppsQuery>({ page: 1, page_size: 20 });
  const [editor, setEditor] = useState<AppEditorTarget>();
  const [manage, setManage] = useState(false);
  const [wizard, setWizard] = useState(false);
  const [created, setCreated] = useState<AiOption>();
  const [diagnosis, setDiagnosis] = useState<AiOption>();
  const [form] = Form.useForm<AiAppsQuery>();
  const { message } = App.useApp();
  const client = useQueryClient();
  const profile = useQuery({ queryKey: [queryKeys.profile], queryFn: fetchProfile });
  const permissions = useAuthStore(s => s.permCodes);
  // 应用跨部门共享，部门操作码不能单独授予全局管理权。
  const admin = profile.isSuccess && !profile.isFetching && profile.data.is_super_admin === true;
  const connections = useQuery({ queryKey: [queryKeys.aiConnections], queryFn: fetchAiConnections,
    enabled: admin && (manage || wizard), gcTime: 0, staleTime: 0 });
  const query = usePagedQuery({ params: filters, setParams: setFilters, staleTime: 0, gcTime: 0,
    queryKey: [queryKeys.aiApps, filters], queryFn: () => fetchAiApps(filters) });
  const options = useQuery({ queryKey: [queryKeys.aiOptions], queryFn: fetchAiOptions, staleTime: 0, gcTime: 0 });
  const pagination = useTablePagination(filters, setFilters, query.data?.total ?? 0);
  const roles = new Map(options.data?.roles.map(role => [role.id, role.name]));
  const [confirm, setConfirm] = useState<RowAction>();
  const change = useMutation({
    networkMode: 'always',
    onMutate: captureQueryIdentity,
    mutationFn: async ({ action, app }: RowAction) => {
      if (action === 'delete') return deleteAiApp(app);
      if (action === 'test') return testAiApp(app.id);
      const { name, version, kind, connection_name, external_id } = app;
      await saveAiApp({ name, version, kind, connection_name, external_id, enabled: !app.enabled }, app.id);
    },
    onSuccess: (_, { action, app }, identity) => {
      if (!isCurrentIdentity(identity)) return;
      if (action === 'delete' && created?.id === app.id) setCreated(undefined);
      message.success(action === 'test' ? '连接测试成功'
        : action === 'delete' ? '应用已删除' : app.enabled ? '应用已停用' : '应用已启用');
    },
    onSettled: async (_, _error, { action }, identity) => {
      if (action !== 'test' && identity) await invalidateAiApps(client, identity);
      setConfirm(undefined);
    },
  });
  const canEdit = admin && permissions.includes('ai:app:save');
  const canDelete = admin && permissions.includes('ai:app:delete');
  const canGrant = admin && permissions.includes('ai:app:grant');
  const canTest = admin && permissions.includes('ai:app:test');
  const canConfirm = confirm?.action === 'delete' ? canDelete : canEdit;
  const busy = change.isPending || query.isFetching;
  const ready = options.isSuccess && !options.isFetching;
  const active = query.isSuccess && query.data.list.find(item => item.id === diagnosis?.id);
  const first = canEdit && query.isSuccess && !query.data.total && !filters.keyword && !filters.platform && filters.enabled === undefined;
  const actions = (app: AiManagedApp) => <Space>
    {canEdit && <Button type="link" size="small" disabled={busy || !ready}
      onClick={() => setEditor({ mode: 'edit', app })}>编辑</Button>}
    {canGrant && <Button type="link" size="small" disabled={busy || !ready}
      onClick={() => setEditor({ mode: 'grant', app })}>授权</Button>}
    {canTest && <Button type="link" size="small" disabled={busy}
      onClick={() => setDiagnosis(app)}>接入诊断</Button>}
    {canTest && <Button type="link" size="small" disabled={busy} title="只读上游元数据，不调用模型"
      loading={change.isPending && change.variables.action === 'test' && change.variables.app.id === app.id}
      onClick={() => change.mutate({ action: 'test', app })}>测试连接</Button>}
    {(canEdit || canDelete) && <Popconfirm open={canConfirm && confirm?.app.id === app.id}
      title={(confirm?.action === 'delete' ? '删除' : app.enabled ? '停用' : '启用') + '“' + app.name + '”？'}
      description={confirm?.action === 'delete' ? '删除后无法再使用此应用。' : '变更后旧对话将只读。'}
      onOpenChange={open => { if (!open && !change.isPending) setConfirm(undefined); }}
      onConfirm={() => { if (canConfirm && confirm && !busy) change.mutate(confirm); }}
      okButtonProps={{ danger: confirm?.action === 'delete', loading: change.isPending, disabled: busy }}
      cancelButtonProps={{ disabled: change.isPending }}>
      <Dropdown trigger={['click']} disabled={busy} menu={{
        items: [
          canEdit ? { key: 'toggle', label: app.enabled ? '停用' : '启用' } : null,
          canDelete ? { key: 'delete', label: '删除', danger: true } : null,
        ],
        onClick: ({ key }) => setConfirm({ app, action: key === 'delete' ? 'delete' : 'toggle' }),
      }}><Button type="link" size="small" aria-label={'更多操作 ' + app.name} icon={<MoreOutlined />} /></Dropdown>
    </Popconfirm>}
  </Space>;
  return <div className="page-stack">
    <Heading icon={<AppstoreOutlined />} title="应用管理" description="配置 AI 应用，管理接入与角色授权"
      actions={admin && <Segmented value={manage ? 'connections' : 'apps'} className={styles.period}
        options={[{ label: '已接入应用', value: 'apps' }, { label: '平台连接', value: 'connections' }]}
        onChange={value => setManage(value === 'connections')} />} />
    {admin && manage ? <>
      <QueryState isPending={connections.isPending} error={connections.error} onRetry={() => connections.refetch()} />
      {connections.isSuccess && <Connections data={connections.data} canEdit={canEdit} canDelete={canDelete}
        refreshing={connections.isFetching} onRefresh={() => void connections.refetch()} />}
    </> : <>
    {created && canTest && <Alert type="success" showIcon closable onClose={() => setCreated(undefined)}
      title={'“' + created.name + '”已接入，可检查配置和成员权限。'}
      action={<Button size="small" disabled={busy} onClick={() => {
        setDiagnosis(created); setCreated(undefined);
      }}>检查接入结果</Button>} />}
    {first && <Card><div className={styles.guide}>
      <div><h2>接入第一个 AI 应用</h2><p>连接 Dify 或 RAGFlow，选择应用并为使用者授权。</p></div>
      <Space wrap><Button type="primary" disabled={!ready || busy} onClick={() => setWizard(true)}>已有平台，开始接入</Button>
        <Button href={deploymentGuide} target="_blank" rel="noopener noreferrer">查看部署指南</Button></Space>
    </div></Card>}
    <Card className="filter-card">
      <Form form={form} layout="vertical" className={styles.filters + ' ' + styles.appFilters}
        onFinish={values => setFilters({ ...values, keyword: values.keyword?.trim(), page: 1, page_size: filters.page_size })}>
        <Form.Item name="keyword" label="应用名称"><Input allowClear maxLength={80} prefix={<SearchOutlined />} placeholder="搜索应用名称" /></Form.Item>
        <Form.Item name="platform" label="接入平台"><Select allowClear placeholder="全部平台"
          options={Object.entries(platforms).map(([value, label]) => ({ value, label }))} /></Form.Item>
        <Form.Item name="enabled" label="状态"><Select allowClear placeholder="全部状态"
          options={[{ value: true, label: '已启用' }, { value: false, label: '已停用' }]} /></Form.Item>
        <Form.Item><Space><Button htmlType="submit" type="primary">查询</Button>
          <Button onClick={() => { form.resetFields(); setFilters({ page: 1, page_size: 20 }); }}>重置</Button></Space></Form.Item>
      </Form>
    </Card>
    <Card className="data-card" title={<Space>应用列表<span className={styles.count}>{query.data?.total ?? '—'}</span></Space>}
      extra={<Space wrap><Button type="text" aria-label="刷新应用列表" icon={<ReloadOutlined />} loading={query.isFetching || options.isFetching}
        onClick={() => { void query.refetch(); void options.refetch(); }} />
        {canEdit && <Button disabled={!ready || busy} onClick={() => setEditor({ mode: 'new' })}>手动新增应用</Button>}
        {canEdit && !first && <Button type="primary" icon={<PlusOutlined />} disabled={!ready || busy}
          onClick={() => setWizard(true)}>接入应用</Button>}
      </Space>}>
      <QueryState isPending={query.isPending || options.isPending} error={query.error ?? options.error}
        onRetry={() => { void query.refetch(); void options.refetch(); }} />
      {query.isSuccess && options.isSuccess && <Table<AiManagedApp> rowKey="id" dataSource={query.data.list} scroll={{ x: 1000 }}
        pagination={{ ...pagination, showTotal: count => '共 ' + count + ' 条' }}
        columns={[
          { title: '应用名称', key: 'name', width: 210, render: (_, app) => <div className={styles.appName}><AppIcon app={app} />{app.name}</div> },
          { title: '接入平台', key: 'platform', width: 148, render: (_, app) =>
            <Typography.Text title={app.connection_name}>{platforms[app.platform]}</Typography.Text> },
          { title: '应用类型', key: 'kind', width: 105, render: (_, app) => kinds[app.kind] },
          { title: '授权角色', key: 'roles', render: (_, app) => app.role_ids.length > 0
            ? <Space wrap>{app.role_ids.map(id => <Tag key={id}>{roles.get(id) ?? '角色 #' + id}</Tag>)}</Space>
            : <Typography.Text type="secondary">仅超级管理员</Typography.Text> },
          { title: '状态', key: 'status', width: 108, render: (_, app) =>
            <Badge status={app.enabled ? 'success' : 'default'} text={app.enabled ? '已启用' : '已停用'} /> },
          { title: '操作', key: 'actions', width: 310, fixed: mobile ? undefined : 'right', hidden: !(canEdit || canDelete || canGrant || canTest),
            render: (_, app) => actions(app) },
        ]} />}
    </Card>
    {editor && options.data && (editor.mode === 'grant' ? canGrant : canEdit)
      && <AppEditor target={editor} options={options.data} onClose={() => setEditor(undefined)} />}
    {canTest && diagnosis && <AppDiagnosis app={diagnosis} onClose={() => setDiagnosis(undefined)}
      onEdit={active && canEdit && ready && !busy ? () => {
        setDiagnosis(undefined); setEditor({ mode: 'edit', app: active });
      } : undefined} />}
    {wizard && canEdit && options.data && (connections.isSuccess
      ? <AppWizard connections={connections.data} roles={options.data.roles} canGrant={canGrant}
          onClose={installed => { setWizard(false); setCreated(installed); }} />
      : <Modal open title="接入应用" footer={null} onCancel={() => setWizard(false)}>
        <QueryState isPending={connections.isPending} error={connections.error} onRetry={() => connections.refetch()} />
      </Modal>)}
    </>}
  </div>;
}
