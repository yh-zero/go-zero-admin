import type { ReactNode } from 'react';
import { Fragment } from 'react';
import { Result, Spin } from 'antd';
import { ApartmentOutlined, FolderOpenOutlined, ReadOutlined, SearchOutlined } from '@ant-design/icons';
import type { AiApp } from '../../api/types';
import { useAuthStore } from '../../stores/auth';
import styles from './ai.module.css';

export function AiAccess({ code, children }: { code: string; children: ReactNode }) {
  const ready = useAuthStore(s => s.permissionsReady);
  const allowed = useAuthStore(s => s.permCodes.includes(code));
  const identity = useAuthStore(s => s.sessionVersion + ':' + s.departmentVersion);
  if (!ready) return <Spin className="route-spinner" />;
  if (!allowed) return <Result status="403" title="当前部门没有此操作权限" />;
  return <Fragment key={identity}>{children}</Fragment>;
}

export function AppIcon({ app }: { app: Pick<AiApp, 'platform'> & Partial<Pick<AiApp, 'kind'>> }) {
  const kind = app.kind === 'chat' || !app.kind ? app.platform : app.kind;
  const Icon = { dify: ReadOutlined, ragflow: FolderOpenOutlined, workflow: ApartmentOutlined, retrieval: SearchOutlined }[kind];
  return <span className={styles.icon + ' ' + styles[kind]} aria-hidden><Icon /></span>;
}

interface HeadingProps { icon: ReactNode; title: string; description: string; actions: ReactNode }
export function Heading({ icon, title, description, actions }: HeadingProps) {
  return <header className={styles.heading}>
    <div className={styles.intro}><span className={styles.icon}>{icon}</span>
      <div><h1>{title}</h1><div>{description}</div></div>
    </div>
    {actions}
  </header>;
}
