import { memo, useState } from 'react';
import { Avatar, Button, Modal, Space, Spin, Tag } from 'antd';
import { useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { ArrowUpOutlined, FilePdfOutlined, FileTextOutlined, FileWordOutlined, UserOutlined } from '@ant-design/icons';
import dayjs from 'dayjs';
import type { AiApp, AiMessage, AiSource } from '../../api/types';
import { captureQueryIdentity } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';
import { AppIcon } from './AiShared';
import { statuses } from './aiLabels';
import { CopyTextButton, SafeMarkdown } from './SafeMarkdown';
import styles from './chat.module.css';

interface TurnProps {
  app?: AiApp;
  question: string;
  answer: string;
  entry?: AiMessage;
  canViewCalls?: boolean;
  pendingRequestId?: string;
}

function RequestInfo({ id, canView }: { id: string; canView?: boolean }) {
  const navigate = useNavigate();
  const client = useQueryClient();
  function viewCall() {
    // 浏览器历史只保留随机索引。请求标识随当前身份的内存缓存清理，刷新后不再恢复。
    const selection = crypto.randomUUID();
    client.setQueryData([queryKeys.aiCallSelection, selection, captureQueryIdentity()], id);
    void navigate('/ai/calls', { state: { selection } });
  }
  return <div className={styles.requestInfo}>
    <span>请求标识 <code>{id}</code></span>
    <Space wrap>
      <CopyTextButton text={id} label="复制请求标识" />
      {canView && <Button type="link" size="small" onClick={viewCall}>查看调用记录</Button>}
    </Space>
  </div>;
}

export const Turn = memo(function Turn({ app, question, answer, entry, canViewCalls, pendingRequestId }: TurnProps) {
  const [source, setSource] = useState<AiSource>();
  const sources = entry?.sources ?? [];
  return <article className={styles.turn}>
    {entry && <time>{dayjs.unix(entry.created_at).format('YYYY-MM-DD HH:mm')}</time>}
    <div className={styles.question}><div>{question}</div><Avatar icon={<UserOutlined />} /></div>
    <div className={styles.answer}>
      {app ? <AppIcon app={app} /> : <Avatar>AI</Avatar>}
      <div>
        <strong>{app?.name ?? '历史回答'}</strong>
        {!entry ? <div className={styles.partial}>{answer || (!pendingRequestId && <Spin size="small" />)}
          {pendingRequestId && <RequestInfo id={pendingRequestId} />}</div>
          : <>
            {entry.status !== 'succeeded' && <>
              <Tag color="warning">{statuses[entry.status]}</Tag>
              <RequestInfo id={entry.request_id} canView={canViewCalls} />
            </>}
            <SafeMarkdown content={answer} citations={{ count: sources.length, open: i => setSource(sources[i - 1]) }} />
            {sources.length > 0 && <section className={styles.sources}>
              <div>参考来源 <span>{sources.length}</span></div>
              <Space wrap>{sources.map((item, i) => {
                const Icon = /\.pdf$/i.test(item.title) ? FilePdfOutlined : /\.docx?$/i.test(item.title) ? FileWordOutlined : FileTextOutlined;
                return <button key={i + ':' + item.title} type="button" title={item.title} onClick={() => setSource(item)}>
                  <Icon /><span>{item.title || '来源 ' + (i + 1)}</span><ArrowUpOutlined rotate={45} />
                </button>;
              })}</Space>
            </section>}
            {answer && <CopyTextButton text={answer} label="复制回答" />}
          </>}
      </div>
    </div>
    {source && <Modal title={source.title || '引用来源'} open onCancel={() => setSource(undefined)} footer={null}>
      <div className={styles.excerpt}>{source.content || '此来源没有返回摘录。'}</div>
    </Modal>}
  </article>;
});
