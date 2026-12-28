import { useRef, useState } from 'react';
import { Alert, App, Button, Empty, Form, Input, Modal, Radio, Segmented, Select, Space, Steps, Switch, Tag } from 'antd';
import { PlusOutlined } from '@ant-design/icons';
import { useIsFetching, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { fetchAiResources, grantAiRoles, saveAiApp, updateAiConnection } from '../../api/ai';
import type { AiConnection, AiConnections, AiOption, AiProtocol, AiResource, AiSaveAppReq } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { captureQueryIdentity, invalidateAiApps, invalidateAiConnections, isCurrentIdentity } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';
import { ApiConflictError, ApiError } from '../../utils/response';
import { AiFields } from './AiFields';
import { kinds, platforms, protocols } from './aiLabels';
import { ConnectionEditor, deploymentGuide } from './Connections';
import { addressError } from './connectionAddress';
import { configurableFields, fieldValues, fixedInputError } from './inputValues';
import styles from './ai.module.css';

interface Selected extends AiResource { connection_id: number; connection_version: number }
interface ResourceProps {
  connection: AiConnection; editable: boolean;
  onBack: () => void; onConflict: () => void; onSelected: (resource: Selected) => void;
}

function Resources({ connection, editable, onBack, onConflict, onSelected }: ResourceProps) {
  const [kind, setKind] = useState<'chat' | 'retrieval'>('chat');
  const [page, setPage] = useState(1);
  const [id, setId] = useState<string>();
  const [manual, setManual] = useState<AiProtocol>();
  const [uncertain, setUncertain] = useState(false);
  const client = useQueryClient();
  const ragflow = connection.platform === 'ragflow';
  const auto = ragflow && connection.protocol === 'auto';
  const params = { connection_name: connection.name, kind: ragflow ? kind : undefined, page, page_size: 20 };
  const resources = useQuery({
    queryKey: [queryKeys.aiResources, connection.id, connection.version, params],
    queryFn: ({ signal }) => fetchAiResources(params, signal),
    staleTime: 0, gcTime: 0, refetchOnReconnect: false,
  });
  const data = resources.isSuccess ? resources.data : undefined;
  const stale = data && (data.connection_id !== connection.id || data.connection_version !== connection.version);
  const selected = ragflow ? data?.list.find(r => r.id === id) : data?.list[0];
  const resource = data && !stale && selected ? {
    ...selected, connection_id: data.connection_id, connection_version: data.connection_version,
  } : undefined;
  const protocol = data?.protocol === 'auto' ? manual : data?.protocol;
  const confirm = useMutation({
    networkMode: 'always', onMutate: captureQueryIdentity,
    mutationFn: ({ item, selected }: { item: Selected; selected: AiProtocol }) => updateAiConnection(item.connection_id, {
      enabled: connection.enabled, version: item.connection_version, protocol: selected,
    }),
    onSuccess: (_, { item }, identity) => {
      if (isCurrentIdentity(identity)) onSelected({ ...item, connection_version: item.connection_version + 1 });
    },
    onError: (error, _, identity) => {
      if (!identity || !isCurrentIdentity(identity)) return;
      if (error instanceof ApiConflictError) onConflict();
      else setUncertain(true);
    },
    onSettled: (_, _error, _selected, identity) => identity && invalidateAiConnections(client, identity),
  });
  const busy = resources.isFetching || confirm.isPending;
  const locked = !connection.id || !editable;
  function changePage(next: number) {
    setId(undefined);
    setManual(undefined);
    setPage(next);
  }
  return <>
    <Space wrap><Tag>{platforms[connection.platform]}</Tag><strong>{connection.name}</strong>
      {ragflow && <Segmented disabled={busy} value={kind} options={[{ label: '对话助手', value: 'chat' }, { label: '数据集', value: 'retrieval' }]}
        onChange={value => { setKind(value as typeof kind); changePage(1); }} />}</Space>
    <QueryState isPending={resources.isPending} error={resources.error} onRetry={() => resources.refetch()} />
    {stale && <Alert type="warning" title="连接已变更，请刷新连接后重新发现资源。" />}
    {data && (!data.list.length ? <Empty description="没有发现可用资源，请核对平台和密钥权限。" /> :
      <Radio.Group className={styles.choices} value={resource?.id} onChange={event => setId(event.target.value)} disabled={busy}>
        {data.list.map(r => <Radio key={r.id} value={r.id}><strong>{r.name || connection.name}</strong>
          <small>{kinds[r.kind]}{ragflow ? ' · ' + r.id : ' · ' + r.fields.length + ' 项参数'}</small></Radio>)}
      </Radio.Group>)}
    {ragflow && (page > 1 || data?.has_more) && <Space>
      <Button disabled={busy || page === 1} onClick={() => changePage(page - 1)}>上一页</Button>
      第 {page} 页<Button disabled={busy || !data?.has_more} onClick={() => changePage(page + 1)}>下一页</Button>
    </Space>}
    {auto && data && <Alert showIcon type="warning" title={locked ? '请联系运维明确配置协议后再接入' :
      data.protocol === 'auto' ? '平台未声明协议，请按实际部署版本选择' : '检测到协议 ' + protocols[data.protocol] + '，请确认并保存'}
      description={!locked && <>切换协议会停用该连接的关联应用、清空授权，旧会话只读。
        {data.protocol === 'auto' && <Radio.Group value={manual} disabled={busy} onChange={event => setManual(event.target.value)}
          options={[{ label: 'v1', value: 'v1' }, { label: 'legacy', value: 'legacy' }]} />}</>} />}
    {uncertain && <Alert type="warning" title="请返回连接列表核对协议后重新选择。" />}
    <Space>{stale ? <Button disabled={confirm.isPending} onClick={() => {
      onConflict();
      void invalidateAiConnections(client, captureQueryIdentity());
    }}>刷新连接</Button> : <Button disabled={confirm.isPending} onClick={onBack}>上一步</Button>}
      <Button type="primary" loading={confirm.isPending}
        disabled={!resource || busy || uncertain || (auto && (locked || !protocol))}
        onClick={() => {
          if (!resource || busy) return;
          if (auto) { if (!locked && protocol) confirm.mutate({ item: resource, selected: protocol }); }
          else onSelected(resource);
        }}>{auto ? '确认协议并继续' : '下一步'}</Button></Space>
  </>;
}

interface Props {
  connections: AiConnections; roles: AiOption[]; canGrant: boolean; onClose: (created?: AiOption) => void;
}
interface Settings { name: string; role_ids?: number[]; enabled: boolean; values?: string[] }

export function AppWizard({ connections, roles, canGrant, onClose }: Props) {
  const [step, setStep] = useState(0);
  const [name, setName] = useState<string>();
  const [adding, setAdding] = useState(false);
  const [resource, setResource] = useState<Selected>();
  const [conflict, setConflict] = useState<Partial<Pick<Settings, 'name' | 'enabled'>>>();
  const [partial, setPartial] = useState('');
  const progress = useRef<'create' | 'grant' | 'enable' | undefined>(undefined);
  const { message } = App.useApp();
  const client = useQueryClient();
  const refreshing = useIsFetching({ queryKey: [queryKeys.aiConnections] }) > 0;
  // 静态连接使用服务端配置。动态连接也可以使用手动填写的公网 HTTPS 地址。
  const available = connections.list.filter(c => c.enabled &&
    (c.id === 0 || (connections.editable && !addressError(c.base_url, connections.allowed_bases))));
  const connection = available.find(c => c.name === name);
  const fields = resource ? configurableFields(resource.kind, resource.fields) : [];
  function selectConnection(selected: string) {
    setName(selected);
    setConflict(undefined);
  }
  // 密钥变化可能指向另一个应用。重新发现后须重新填写固定值并选择授权角色。
  function rediscover(draft: Partial<Pick<Settings, 'name' | 'enabled'>> = {}) {
    setConflict(draft);
    setResource(undefined);
    setStep(0);
  }
  const install = useMutation({
    networkMode: 'always', gcTime: 0, onMutate: captureQueryIdentity,
    mutationFn: async ({ config, roleIds, enabled }: { config: AiSaveAppReq; roleIds: number[]; enabled: boolean }) => {
      const identity = captureQueryIdentity();
      // 新应用版本从 1 开始。授权成功后版本加一，遇到并发更新则中止后续写入。
      const { id } = await saveAiApp(config);
      if (!Number.isSafeInteger(id) || id <= 0) throw new Error('未收到应用编号');
      let version = 1;
      if (roleIds.length && isCurrentIdentity(identity)) {
        progress.current = 'grant';
        await grantAiRoles({ id, version }, roleIds);
        version++;
      }
      if (enabled && isCurrentIdentity(identity)) {
        progress.current = 'enable';
        const { name, connection_name, connection_id, connection_version, kind, external_id } = config;
        await saveAiApp({ name, connection_name, connection_id, connection_version, kind, external_id, enabled, version }, id);
      }
      return { id, name: config.name };
    },
    onSuccess: (created, _args, identity) => {
      if (isCurrentIdentity(identity)) { message.success('应用已接入'); onClose(created); }
    },
    onError: (error, { config, enabled }, identity) => {
      if (!identity || !isCurrentIdentity(identity)) return;
      const rejected = error instanceof ApiConflictError;
      if (progress.current === 'grant') setPartial(rejected ? '应用已创建，授权冲突，已中止启用。请在应用列表核对角色。'
        : '应用已创建，授权未确认，已中止启用。请在应用列表核对角色后再启用。');
      else if (progress.current === 'enable') setPartial(rejected ? '应用已创建，启用冲突。请在应用列表核对连接和状态。'
        : '应用已创建，启用结果未确认。请在应用列表核对状态，无需再次创建。');
      else if (rejected) rediscover({ name: config.name, enabled });
      else if (!(error instanceof ApiError) || error.code === 409 || error.code >= 499) setPartial('创建结果未确认，请在应用列表核对，避免重复接入。');
    },
    onSettled: async (_, error, _args, identity) => {
      if (identity) {
        if (error instanceof ApiConflictError) await invalidateAiConnections(client, identity);
        else await invalidateAiApps(client, identity);
      }
      progress.current = undefined;
    },
  });
  const busy = install.isPending;
  const create = (settings: Settings) => {
    if (!resource || !connection || progress.current || partial || busy) return;
    const dify = connection.platform === 'dify';
    const constants = fieldValues(fields, settings.values);
    const invalid = fixedInputError(resource.fields, constants, resource.kind);
    if (invalid) { message.warning(invalid); return; }
    progress.current = 'create';
    install.mutate({ enabled: settings.enabled, roleIds: canGrant ? settings.role_ids ?? [] : [], config: {
      name: settings.name.trim(), kind: resource.kind, connection_name: connection.name, version: 0, enabled: false,
      connection_id: resource.connection_id, connection_version: resource.connection_version,
      external_id: dify ? '' : resource.id, ...(dify && { sync_fields: true, constants }),
    } });
  };
  if (adding) return <ConnectionEditor data={connections} onClose={() => setAdding(false)}
    onSaved={selected => { selectConnection(selected); setAdding(false); }} />;
  return <Modal open title="接入应用" width={620} footer={null} mask={{ closable: false }} closable={!busy} keyboard={!busy} onCancel={() => onClose()}>
    <Steps size="small" current={step} items={[{ title: '选择连接' }, { title: '发现资源' }, { title: '应用设置' }]} />
    <div className={styles.step}>
      {step === 0 && <>
        {conflict && <Alert type="warning" showIcon title={connection ? '请重新发现资源，并重新核对固定值和角色授权。' : '原连接已不可用，请选择其他连接。'} />}
        <Select aria-label="选择平台连接" value={connection?.name} placeholder="选择可用的平台连接" onChange={selectConnection} showSearch={{ optionFilterProp: 'label' }}
          options={available.map(c => ({ value: c.name, label: platforms[c.platform] + ' · ' + c.name }))} />
        <Space wrap>
          {connections.editable && <Button icon={<PlusOutlined />} onClick={() => setAdding(true)}>新增连接</Button>}
          <a href={deploymentGuide} target="_blank" rel="noopener noreferrer">查看部署指南</a>
        </Space>
        {!available.length && <Alert type="info" title="暂无可用连接。请新增或启用连接，或联系运维核对允许的地址和加密配置。" />}
        <Space><Button type="primary" disabled={!connection || busy || refreshing} onClick={() => setStep(1)}>{conflict ? '重新发现资源' : '下一步'}</Button></Space>
      </>}
      {step > 0 && !connection && !partial && <Alert type="warning" title="连接已不可用，请重新选择。" action={<Button onClick={() => setStep(0)}>上一步</Button>} />}
      {step === 1 && connection && <Resources connection={connection} editable={connections.editable} onBack={() => setStep(0)} onConflict={() => rediscover()}
        onSelected={selected => { setResource(selected); setStep(2); }} />}
      {step === 2 && (partial ? <Alert type="warning" showIcon title={partial}
        action={<Button onClick={() => onClose()}>查看应用</Button>} /> :
        connection && resource && <Form<Settings> layout="vertical" initialValues={{ name: resource.name || connection.name, enabled: true, ...conflict }} onFinish={create} disabled={busy}>
          <p className={styles.hint}>{connection.name} · {platforms[connection.platform]} · {kinds[resource.kind]}</p>
          <Form.Item name="name" label="应用名称" rules={[{ required: true, whitespace: true, max: 80, message: '请输入 1 至 80 字的名称' }]}>
            <Input maxLength={80} allowClear />
          </Form.Item>
          <AiFields fields={fields} constants={{}} />
          {canGrant && <Form.Item name="role_ids" label="授权角色" extra="授权在所有部门生效。未选择时仅超级管理员可用。成员还需工作台菜单和使用权限。">
            <Select mode="multiple" maxCount={500} allowClear placeholder="选择角色" showSearch={{ optionFilterProp: 'label' }}
              options={roles.map(role => ({ value: role.id, label: role.name }))} />
          </Form.Item>}
          <Form.Item name="enabled" valuePropName="checked" label="接入后启用"><Switch /></Form.Item>
          <Space><Button onClick={() => setStep(1)}>上一步</Button>
            <Button type="primary" htmlType="submit" loading={busy}>完成接入</Button></Space>
        </Form>)}
    </div>
  </Modal>;
}
