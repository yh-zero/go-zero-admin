import { useState, type ReactNode } from 'react';
import { Button, Empty, Select, Space, Typography } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { fetchUsers } from '../api/user';
import { queryKeys } from '../utils/queryKeys';
import { QueryState } from './QueryState';
import styles from './ActiveUserSelect.module.css';

export interface ActiveUserChoice { value: number; label: ReactNode }
interface Props {
  id?: string;
  enabled: boolean;
  placeholder: string;
  cacheKey: string;
  disabled?: boolean;
  value?: ActiveUserChoice;
  onChange?: (value?: ActiveUserChoice) => void;
}

export function ActiveUserSelect({ id, enabled, disabled, value, onChange, placeholder, cacheKey }: Props) {
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const params = { username: search, status: 1, page, page_size: 20 };
  const users = useQuery({ queryKey: [queryKeys.users, cacheKey, params], queryFn: () => fetchUsers(params), enabled, gcTime: 0 });
  return <Select id={id} labelInValue allowClear showSearch={{ filterOption: false, onSearch: keyword => { setSearch(keyword); setPage(1); } }}
    value={value} onChange={onChange} disabled={disabled || !enabled ? true : undefined} loading={users.isFetching}
    placeholder={enabled ? placeholder : '需要用户查询权限'}
    options={users.isError ? [] : users.data?.list.map(user => ({ value: user.id, label: user.id === value?.value ? value.label
      : `${user.real_name || user.nickname || user.username}（${user.username}）` }))}
    notFoundContent={users.isError ? <QueryState error={users.error} onRetry={() => void users.refetch()} />
      : users.isPending ? '正在加载…' : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有可选用户" />}
    popupRender={menu => <>{menu}<div className={styles.paging} onMouseDown={event => event.preventDefault()}>
      <Typography.Text type="secondary">第 {page} 页</Typography.Text><Space size="small">
        <Button size="small" disabled={page <= 1 || users.isFetching} onClick={() => setPage(current => current - 1)}>上一页</Button>
        <Button size="small" disabled={!users.isSuccess || page * 20 >= users.data.total || users.isFetching}
          onClick={() => setPage(current => current + 1)}>下一页</Button>
      </Space></div></>} />;
}
