import { memo, useState } from 'react';
import { Avatar, Modal, Space, Spin, Tag } from 'antd';
import { ArrowUpOutlined, FilePdfOutlined, FileTextOutlined, FileWordOutlined, UserOutlined } from '@ant-design/icons';
import dayjs from 'dayjs';
import type { AiApp, AiMessage, AiSource } from '../../api/types';
import { AppIcon } from './AiShared';
import { statuses } from './aiLabels';
import { CopyTextButton, SafeMarkdown } from './SafeMarkdown';
import styles from './chat.module.css';

interface TurnProps {
  app: AiApp;
  question: string;
  answer: string;
  entry?: AiMessage;
}

export const Turn = memo(function Turn({ app, question, answer, entry }: TurnProps) {
  const [source, setSource] = useState<AiSource>();
  const sources = entry?.sources ?? [];
  return <article className={styles.turn}>
    {entry && <time>{dayjs.unix(entry.created_at).format('YYYY-MM-DD HH:mm')}</time>}
    <div className={styles.question}><div>{question}</div><Avatar icon={<UserOutlined />} /></div>
    <div className={styles.answer}>
      <AppIcon app={app} />
      <div>
        <strong>{app.name}</strong>
        {!entry ? <div className={styles.partial}>{answer || <Spin size="small" />}</div>
          : <>
            {entry.status !== 'succeeded' && <Tag color="warning">{statuses[entry.status]}</Tag>}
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
