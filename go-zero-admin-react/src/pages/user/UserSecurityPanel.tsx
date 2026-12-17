import { useState } from 'react';
import { App, Button, Descriptions, Popconfirm, Space, Tag } from 'antd';
import { LockOutlined, LogoutOutlined, UnlockOutlined } from '@ant-design/icons';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { UserInfo } from '../../api/types';
import { fetchUserSecurityEvents, revokeUserSessions, unlockUserSecurity } from '../../api/user';
import { SecurityEventList } from '../../components/SecurityEventList';
import { formatTime } from '../../utils/format';
import { queryKeys } from '../../utils/queryKeys';

interface Props { user: UserInfo }

export function UserSecurityPanel({ user }: Props) {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [now] = useState(() => Math.floor(Date.now() / 1000));
  const locked = user.locked_until > now;
  const refresh = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: [queryKeys.user, user.id] }),
      client.invalidateQueries({ queryKey: [queryKeys.users] }),
      client.invalidateQueries({ queryKey: [queryKeys.userSecurityEvents, user.id] }),
    ]);
  };
  const unlock = useMutation({
    mutationFn: () => unlockUserSecurity(user.id),
    onSuccess: async () => { await refresh(); void message.success('已解除登录锁定'); },
  });
  const revoke = useMutation({
    mutationFn: () => revokeUserSessions(user.id),
    onSuccess: async () => { await refresh(); void message.success('已强制退出全部设备'); },
  });
  return <Space orientation="vertical" className="user-security-panel" size={16}>
    <Descriptions title="账号安全" column={1} bordered size="small" items={[
      { key: 'lock', label: '登录锁定', children: locked ? <Tag color="warning"><LockOutlined /> 锁定至 {formatTime(user.locked_until)}</Tag> : <Tag color="success">未锁定</Tag> },
      { key: 'failed', label: '连续失败次数', children: user.failed_login_count },
    ]} extra={<Space>
      <Popconfirm title="解除该用户的登录锁定？" onConfirm={() => unlock.mutate()} disabled={!locked || unlock.isPending}>
        <Button icon={<UnlockOutlined />} disabled={!locked || unlock.isPending} loading={unlock.isPending}>解除锁定</Button>
      </Popconfirm>
      <Popconfirm title="强制该用户全部设备下线？" description="该用户的访问令牌和刷新令牌都会立即失效。" onConfirm={() => revoke.mutate()} disabled={revoke.isPending}>
        <Button danger icon={<LogoutOutlined />} loading={revoke.isPending}>强制下线</Button>
      </Popconfirm>
    </Space>} />
    <SecurityEventList queryKey={[queryKeys.userSecurityEvents, user.id]} queryFn={params => fetchUserSecurityEvents(user.id, params)} />
  </Space>;
}
