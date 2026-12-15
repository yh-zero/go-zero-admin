import { Badge, Button } from 'antd';
import { BellOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { unreadQuery } from '../utils/notificationQueries';

export function NotificationBell() {
  const navigate = useNavigate();
  const query = useQuery(unreadQuery);
  return <Badge count={query.data?.unread_count ?? 0} size="small" offset={[-2, 4]}>
    <Button type="text" aria-label="通知中心" icon={<BellOutlined />} onClick={() => navigate('/sys/notifications')} />
  </Badge>;
}
