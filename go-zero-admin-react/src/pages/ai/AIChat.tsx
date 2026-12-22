import { useEffect, useRef, useState } from 'react';
import { Alert, App, Button, Drawer, Dropdown, Empty, Form, Grid, Input, Space, Tag, Tooltip } from 'antd';
import {
  ArrowDownOutlined, ArrowUpOutlined, DownOutlined, FullscreenExitOutlined, FullscreenOutlined,
  MenuOutlined, MessageOutlined, PaperClipOutlined, PlusOutlined, ReloadOutlined, StopOutlined,
} from '@ant-design/icons';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { Link, useSearchParams } from 'react-router-dom';
import { createStore, useStore, type StoreApi } from 'zustand';
import { useShallow } from 'zustand/react/shallow';
import { fetchProfile } from '../../api/profile';
import { fetchAiThread, fetchAiThreads, fetchAiWorkspace } from '../../api/ai';
import type { AiApp, AiMessage, AiThread, PageResult } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { queryKeys } from '../../utils/queryKeys';
import { AiAccess, AppIcon } from './AiShared';
import { AiFields } from './AiFields';
import { inputBudgetError, messageInputs } from './inputValues';
import { kinds, platforms } from './aiLabels';
import { useAiSend, type Pending } from './useAiSend';
import { useAiPages } from './useAiPages';
import { useChatScroll } from './useChatScroll';
import { Turn } from './Turn';
import styles from './chat.module.css';

function nextPage<T>(last: PageResult<T>, pages: PageResult<T>[]) {
  return last.list.length && pages.reduce((sum, page) => sum + page.list.length, 0) < last.total ? pages.length + 1 : undefined;
}

export default function AIChat() {
  return <AiAccess code="ai:chat:use"><Workspace /></AiAccess>;
}

type Drafts = Record<string, string | Pending>;

interface SidebarProps {
  apps: AiApp[]; current: AiApp; threadId?: number; busy: boolean;
  drafts: StoreApi<Drafts>;
  onSelect: (appId: number, threadId?: number) => void;
}

function PendingRequests({ apps, drafts, busy, onSelect }: SidebarProps) {
  const waiting = useStore(drafts, useShallow(state => Object.values(state)
    .filter((item): item is Pending => typeof item !== 'string' && !!item.notice)));
  if (!waiting.length) return null;
  return <div className={styles.waiting}>{waiting.map(({ request }) => {
    const app = apps.find(a => a.id === request.app_id && a.version === request.app_version);
    return app && <Button key={request.request_id} size="small" disabled={busy} title={request.request_id}
      onClick={() => onSelect(app.id, request.thread_id)}>待核对 · {app.name} · {request.request_id.slice(-6)}</Button>;
  })}</div>;
}

function Sidebar(props: SidebarProps) {
  const { apps, current, threadId, busy, onSelect } = props;
  const [keyword, setKeyword] = useState('');
  const history = useInfiniteQuery({
    queryKey: [queryKeys.aiThreads, keyword], initialPageParam: 1, staleTime: 0, gcTime: 0,
    queryFn: ({ pageParam, signal }) => fetchAiThreads(keyword, pageParam, signal),
    getNextPageParam: nextPage<AiThread>,
  });
  return <aside className={styles.sidebar}>
    <Button type="primary" icon={<PlusOutlined />} size="large" block disabled={busy}
      onClick={() => onSelect(current.id)}>新建对话</Button>
    <Input.Search allowClear maxLength={120} placeholder="搜索会话" onSearch={value => setKeyword(value.trim())} />
    <PendingRequests {...props} />
    <h2>我的应用</h2>
    <div className={styles.apps}>{apps.map(app =>
      <button key={app.id} type="button" disabled={busy} title={app.name} aria-current={app.id === current.id}
        onClick={() => onSelect(app.id)}><AppIcon app={app} /><span>{app.name}</span></button>)}</div>
    <h2>最近会话</h2>
    <div className={styles.history}>
      <QueryState isPending={history.isPending} error={history.error} onRetry={() => history.refetch()} />
      {history.isSuccess && history.data.pages[0]?.total === 0 && <small>{keyword ? '未找到匹配的会话' : '暂无会话'}</small>}
      {history.isSuccess && history.data.pages.flatMap(page => page.list).map(thread =>
        <button key={thread.id} type="button" aria-current={threadId === thread.id} title={thread.title} disabled={busy}
          onClick={() => onSelect(thread.app_id, thread.id)}><MessageOutlined /><span>{thread.title}</span></button>)}
      {history.hasNextPage && <Button type="link" loading={history.isFetchingNextPage}
        onClick={() => void history.fetchNextPage()}>更多会话</Button>}
    </div>
  </aside>;
}

function Workspace() {
  const { canSetup, canViewCalls } = useAiPages();
  const profile = useQuery({ queryKey: [queryKeys.profile], queryFn: fetchProfile, enabled: canSetup });
  const [params] = useSearchParams();
  const requestedApp = Number(params.get('app_id'));
  const mobile = Grid.useBreakpoint().lg === false;
  const [open, setOpen] = useState(false);
  const [wide, setWide] = useState(false);
  const [selection, setSelection] = useState<{ appId?: number; threadId?: number; revision: number }>({
    revision: 0, appId: Number.isSafeInteger(requestedApp) && requestedApp > 0 ? requestedApp : undefined,
  });
  const [busy, setBusy] = useState(false);
  // 草稿和待确认请求仅存在当前工作台内存中。切换身份时 AiAccess 会卸载工作台。
  const [drafts] = useState(() => createStore<Drafts>(() => ({})));
  const workspace = useQuery({ queryKey: [queryKeys.aiWorkspace], queryFn: fetchAiWorkspace, staleTime: 0, gcTime: 0 });
  useEffect(() => {
    if (!workspace.data) return;
    // 原目标停用或换版时销毁旧草稿，不把旧输入转交给新上游。
    const current = new Set(workspace.data.list.map(app => app.id + ':' + app.version));
    const entries = Object.entries(drafts.getState());
    const kept = entries.filter(([key]) => current.has(key.slice(0, key.lastIndexOf(':'))));
    if (kept.length !== entries.length) drafts.setState(Object.fromEntries(kept), true);
  }, [workspace.data, drafts]);
  if (!workspace.isSuccess) return <QueryState isPending={workspace.isPending} error={workspace.error} onRetry={() => workspace.refetch()} />;
  const apps = workspace.data.list;
  const current = selection.appId ? apps.find(a => a.id === selection.appId) : apps[0];
  if (!current) return <div className={styles.empty}>
    <Empty description={apps.length ? '当前应用已不可用' : '暂无可用应用，请联系管理员配置连接并为角色授权。'}>
      <Space wrap>
        {canSetup && profile.isSuccess && profile.data.is_super_admin && <Link to="/ai/apps">前往应用管理</Link>}
        <Button icon={<ReloadOutlined />} loading={workspace.isFetching} onClick={() => {
          setSelection({ revision: selection.revision + 1 });
          void workspace.refetch();
        }}>刷新应用</Button>
      </Space>
    </Empty>
  </div>;
  const select = (appId: number, threadId?: number) => {
    if (busy) return;
    setOpen(false);
    if (appId !== current.id || threadId !== selection.threadId) {
      setSelection({ appId, threadId, revision: selection.revision + 1 });
    }
  };
  const sidebar = <Sidebar apps={apps} current={current} threadId={selection.threadId} drafts={drafts} busy={busy} onSelect={select} />;
  return <div className={styles.panel + (wide ? ' ' + styles.wide : '')}
    onKeyDown={event => { if (event.key === 'Escape') setWide(false); }}>
    {mobile ? <Drawer title="我的对话" size={300} placement="left" open={open} onClose={() => setOpen(false)}>{sidebar}</Drawer> : sidebar}
    <div className={styles.chat}>
      <header className={styles.header}>
        {mobile && <Button type="text" icon={<MenuOutlined />} aria-label="我的对话" onClick={() => setOpen(true)} />}
        <AppIcon app={current} />
        <Dropdown trigger={['click']} disabled={busy} menu={{
          items: apps.map(a => ({ key: String(a.id), label: a.name, icon: <AppIcon app={a} /> })),
          onClick: ({ key }) => select(Number(key)),
        }}>
          <button type="button" disabled={busy} className={styles.switcher}><strong>{current.name}</strong><DownOutlined /></button>
        </Dropdown>
        <Tag variant="filled">{platforms[current.platform]}</Tag>
        <Space size={2}>
          <Tooltip title="刷新应用"><Button type="text" aria-label="刷新应用" disabled={busy} loading={workspace.isFetching}
            onClick={() => void workspace.refetch()} icon={<ReloadOutlined />} /></Tooltip>
          <Button type="text" aria-label={wide ? '退出全屏' : '全屏'} onClick={() => setWide(!wide)}
            icon={wide ? <FullscreenExitOutlined /> : <FullscreenOutlined />} />
        </Space>
      </header>
      <ChatPanel key={[current.id, current.version, selection.revision].join(':')} app={current} threadId={selection.threadId}
        drafts={drafts} canViewCalls={canViewCalls}
        onChangeBusy={setBusy} onNew={() => select(current.id)}
        onThread={threadId => setSelection(prev => ({ ...prev, appId: current.id, threadId }))} />
    </div>
  </div>;
}

interface ChatPanelProps {
  app: AiApp; threadId?: number;
  drafts: StoreApi<Drafts>;
  canViewCalls: boolean;
  onThread: (id: number) => void; onNew: () => void; onChangeBusy: (busy: boolean) => void;
}

function ChatPanel({ app, threadId, drafts, canViewCalls, onThread, onNew, onChangeBusy }: ChatPanelProps) {
  const draftKey = [app.id, app.version, threadId ?? 0].join(':');
  const stored = useStore(drafts, state => state[draftKey]);
  const draft = typeof stored === 'string' ? stored : '';
  function setDraft(value?: string | Pending) {
    if (value) drafts.setState({ [draftKey]: value });
    else {
      const next = { ...drafts.getState() };
      delete next[draftKey];
      drafts.setState(next, true);
    }
  }
  const [last, setLast] = useState<AiMessage>();
  const [reading, setReading] = useState(false);
  const [form] = Form.useForm<{ values?: string[] }>();
  const workflow = app.kind === 'workflow' && app.synced;
  const fileInput = useRef<HTMLInputElement>(null);
  const { message } = App.useApp();
  const send = useAiSend({
    pending: typeof stored === 'string' ? undefined : stored, setPending: setDraft,
    onSaved: entry => { setLast(entry); onThread(entry.thread_id); },
    onRejected: (request, error) => {
      if (!workflow) setDraft(request.question);
      if (app.fields?.length) form.setFieldValue('values', app.fields.map(field =>
        workflow && field.name === 'query' ? request.question
          : request.inputs && Object.hasOwn(request.inputs, field.name) ? request.inputs[field.name] : undefined));
      if (error) message.error(error);
    },
    onChangeBusy,
  });
  const history = useInfiniteQuery({
    queryKey: [queryKeys.aiMessages, threadId], enabled: !!threadId, initialPageParam: 1,
    queryFn: ({ pageParam, signal }) => fetchAiThread(threadId!, pageParam, signal),
    staleTime: 0, gcTime: 0, getNextPageParam: nextPage<AiMessage>,
  });
  const thread = history.data?.pages[0]?.thread;
  const entries = history.isSuccess ? history.data.pages.toReversed().flatMap(page => page.list) : [];
  if (last && !history.isError && !entries.some(entry => entry.id === last.id)) entries.push(last);
  const { viewportProps, contentRef, showLatest, scrollToLatest, prepareForHistory, finishHistory } = useChatScroll({ sending: send.busy, firstMessageId: entries[0]?.id });
  const readOnly = thread && (thread.app_version !== app.version || thread.app_id !== app.id || thread.id !== threadId);
  const disabled = !!send.pending || send.busy || reading || (!!threadId && (!history.isSuccess || history.isFetching));
  const latest = entries.at(-1);
  const blocked = latest?.status === 'running';
  function submit({ values = [] }: { values?: string[] }) {
    const { question, inputs } = messageInputs(app, draft, values);
    if (disabled || blocked || readOnly || !question) return;
    if (Array.from(question).length > 16000) { message.warning('问题最多 16000 字'); return; }
    const invalid = inputBudgetError(app, inputs);
    if (invalid) { message.warning(invalid); return; }
    send.send({ app_id: app.id, app_version: app.version, thread_id: threadId, question, inputs, request_id: crypto.randomUUID() });
  }
  async function attach(file: File) {
    if (disabled) return;
    if (!/\.(txt|md)$/i.test(file.name) || file.size > 64000) { message.warning('请选择 64 KB 以内的 TXT 或 Markdown 文本'); return; }
    setReading(true);
    onChangeBusy(true);
    try {
      const content = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
      if (!fileInput.current) return;
      const next = [draft, content].filter(Boolean).join('\n\n');
      if (Array.from(next).length > 16000) message.warning('问题与附件合计不能超过 16000 字');
      else setDraft(next);
    } catch { message.warning('无法读取文件，请使用 UTF-8 文本'); }
    finally { setReading(false); onChangeBusy(false); }
  }
  return <>
    <div className={styles.viewport} {...viewportProps} tabIndex={0} aria-label="对话内容">
      <div ref={contentRef} className={styles.entries}>
        {threadId && <QueryState isPending={history.isPending && !last} error={history.error} onRetry={() => history.refetch()} />}
        {history.hasNextPage && <Button type="link" loading={history.isFetchingNextPage} disabled={send.busy} onClick={async () => {
          prepareForHistory();
          try { await history.fetchNextPage(); } finally { finishHistory(); }
        }}>查看更早的消息</Button>}
        {!threadId && !send.pending && <div className={styles.welcome}>
          <AppIcon app={app} /><h2>{app.name}</h2>
          <span>{workflow ? '确认参数后运行工作流' : app.kind === 'retrieval' ? '输入关键词，检索已授权的资料' : app.kind === 'workflow' ? '输入任务内容，运行工作流' : '今天想了解什么？'}</span>
        </div>}
        {entries.map(entry => <Turn key={entry.id} app={app} question={entry.question} answer={entry.answer} entry={entry}
          canViewCalls={canViewCalls && !send.pending} />)}
        {send.pending && !entries.some(entry => entry.request_id === send.pending?.request.request_id) &&
          <Turn app={app} question={send.pending.request.question} answer={send.pending.answer}
            pendingRequestId={send.pending.notice ? send.pending.request.request_id : undefined} />}
      </div>
    </div>
    {showLatest && <Button className={styles.latest} onClick={scrollToLatest} icon={<ArrowDownOutlined />}>回到最新</Button>}
    <footer className={styles.footer}>
      {send.pending?.notice && <Alert type="warning" title={send.pending.notice} action={<Space wrap>
        <Button size="small" loading={send.busy} onClick={send.recheck}>重查结果</Button>
        {send.pending.missing && <Button size="small" disabled={send.busy} onClick={send.recover}>取回问题</Button>}
      </Space>} />}
      {readOnly ? <Alert type="info" title="应用已更新，此会话仅供查看。"
        action={<Button type="primary" onClick={onNew}>新建对话</Button>} />
        : blocked ? <Alert type="info" title="上一条请求仍在处理中。"
          action={<Button loading={history.isFetching} onClick={() => void history.refetch()}>刷新结果</Button>} />
        : <Form form={form} layout="vertical" onFinish={submit} disabled={disabled} scrollToFirstError>
          {!!app.fields?.length && <div className={styles.parameters}>
            <AiFields fields={app.fields} workflow={workflow} remaining={app.input_remaining} />
          </div>}
          <div className={styles.composer}>
          {!workflow && <Input.TextArea variant="borderless" placeholder={'输入问题，向' + app.name + '提问…'} value={draft} disabled={disabled}
            onChange={event => setDraft(event.target.value)} autoSize={{ minRows: 2, maxRows: 7 }}
            onPressEnter={event => {
              if (!event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); form.submit(); }
            }} />}
          <div>
            <input hidden ref={fileInput} type="file" accept=".txt,.md" onChange={event => {
              const file = event.target.files?.[0];
              if (file) void attach(file);
              event.target.value = '';
            }} />
            {!workflow && <Tooltip title="将 TXT 或 Markdown 文本插入问题，确认后再发送">
              <Button type="text" aria-label="插入文本附件" icon={<PaperClipOutlined />} disabled={disabled} onClick={() => fileInput.current?.click()} />
            </Tooltip>}
            <small>{workflow ? (app.fields.some(field => field.name === 'query') ? '仅提问内容保存到会话' : '参数不会保存到会话')
              : (app.kind !== 'chat' ? kinds[app.kind] + ' · ' : '') + 'Enter 发送'}</small>
            {send.busy && send.pending && !send.pending.notice
              ? <Button type="primary" aria-label="停止生成" disabled={false} icon={<StopOutlined />} onClick={send.cancel} />
              : <Button type="primary" aria-label={workflow ? '运行工作流' : '发送'} icon={<ArrowUpOutlined />}
                disabled={disabled || (!workflow && !draft.trim())} htmlType="submit">{workflow && '运行工作流'}</Button>}
          </div>
          </div>
        </Form>}
      <small>内容由 AI 生成，请核实重要信息</small>
    </footer>
  </>;
}
