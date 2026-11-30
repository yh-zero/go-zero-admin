import { useState } from 'react';
import { Alert, Button, Space } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { fetchSecurityEvents } from '../api/auth';
import { useAuthStore } from '../stores/auth';
import { queryKeys } from '../utils/queryKeys';
import { abnormalDismissKey, dismissAbnormal, isAbnormalDismissed } from './abnormalLoginNoticeUtils';

export function AbnormalLoginNotice({ enabled }: { enabled: boolean }) {
  const navigate = useNavigate();
  const sessionId = useAuthStore(state => state.sessionId);
  const [dismissedId, setDismissedId] = useState(0);
  const events = useQuery({
    queryKey: [queryKeys.securityEvents, 'global-notice'],
    queryFn: () => fetchSecurityEvents({ page: 1, page_size: 1, action: 'abnormal_login' }),
    enabled,
    staleTime: 30_000,
  });
  const count = events.data?.abnormal_count ?? 0;
  const latestId = events.data?.list[0]?.id ?? 0;
  const dismissKey = abnormalDismissKey(sessionId, latestId);
  const dismissed = dismissedId === latestId || (latestId > 0 && isAbnormalDismissed(sessionStorage, dismissKey));
  if (!enabled || count <= 0 || latestId <= 0 || dismissed) return null;
  return <Alert className="integration-alert" type="warning" showIcon
    message={`最近 7 天检测到 ${count} 次异常登录`}
    description="如出现非本人设备或地点，请立即修改密码并退出全部设备。"
    action={<Space><Button size="small" onClick={() => navigate('/sys/profile')}>查看安全事件</Button>
      <Button size="small" onClick={() => { dismissAbnormal(sessionStorage, dismissKey); setDismissedId(latestId); }}>知道了</Button></Space>} />;
}
