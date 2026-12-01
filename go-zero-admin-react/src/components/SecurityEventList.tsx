import { useState } from 'react';
import { Alert, Button, Card, Form, Select, Space, Table, Tag, Typography } from 'antd';
import { ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import type { GetSecurityEventsReq, SecurityEventInfo, SecurityEventsResp } from '../api/types';
import { useTablePagination } from '../hooks/useTablePagination';
import { formatTime } from '../utils/format';

const actionOptions = [
  { value: 'login_success', label: '登录成功' },
  { value: 'login_failed', label: '登录失败' },
  { value: 'login_locked', label: '临时锁定' },
  { value: 'abnormal_login', label: '异常登录' },
  { value: 'password_changed', label: '修改密码' },
  { value: 'admin_reset_password', label: '管理员重置密码' },
  { value: 'admin_unlock', label: '管理员解锁' },
  { value: 'admin_force_logout', label: '管理员强制下线' },
  { value: 'device_revoked', label: '退出设备' },
  { value: 'logout_all', label: '退出全部设备' },
];

const actionLabels = Object.fromEntries(actionOptions.map(item => [item.value, item.label]));

interface Props {
  queryKey: readonly unknown[];
  queryFn: (params: GetSecurityEventsReq) => Promise<SecurityEventsResp>;
}

export function SecurityEventList({ queryKey, queryFn }: Props) {
  const [filterForm] = Form.useForm<GetSecurityEventsReq>();
  const [params, setParams] = useState<GetSecurityEventsReq>({ page: 1, page_size: 10 });
  const events = useQuery({
    queryKey: [...queryKey, params],
    queryFn: () => queryFn(params),
  });
  const pagination = useTablePagination(params, setParams, events.data?.total ?? 0);
  const abnormalCount = events.data?.abnormal_count ?? 0;
  return <Card className="data-card" title={<Space><SafetyCertificateOutlined />安全事件</Space>} extra={<Space>
    <Form form={filterForm} layout="inline" onFinish={values => setParams({ ...values, page: 1, page_size: params.page_size })}>
      <Form.Item name="action"><Select allowClear placeholder="全部事件" className="filter-select" options={actionOptions} /></Form.Item>
      <Form.Item><Space><Button htmlType="submit">筛选</Button><Button icon={<ReloadOutlined />} aria-label="刷新安全事件" onClick={() => void events.refetch()} loading={events.isFetching} /></Space></Form.Item>
    </Form>
  </Space>}>
    {abnormalCount > 0 && <Alert className="security-alert" type="warning" showIcon
      message={`最近 7 天检测到 ${abnormalCount} 次异常登录`}
      description="如出现非本人设备或地点，请立即修改密码并退出全部设备。" />}
    <Table<SecurityEventInfo> rowKey="id" size="small" loading={events.isFetching} dataSource={events.data?.list ?? []}
      pagination={pagination} scroll={{ x: 760 }} locale={{ emptyText: '暂无安全事件' }} columns={[
        { title: '事件', dataIndex: 'action', key: 'action', render: (action: string) => <Tag color={action === 'abnormal_login' || action === 'login_locked' ? 'warning' : 'default'}>{actionLabels[action] ?? action}</Tag> },
        { title: '结果', dataIndex: 'result', key: 'result', width: 90, render: (result: number) => result === 1 ? <Tag color="success">成功</Tag> : <Tag color="error">失败</Tag> },
        { title: 'IP', dataIndex: 'ip', key: 'ip', render: (ip: string) => ip || '—' },
        { title: '说明', dataIndex: 'detail', key: 'detail', render: (detail: string) => detail || '—' },
        { title: '时间', dataIndex: 'created_at', key: 'created_at', width: 170, render: formatTime },
      ]} />
    {events.error && <Typography.Text type="danger">安全事件加载失败，请刷新重试。</Typography.Text>}
  </Card>;
}
