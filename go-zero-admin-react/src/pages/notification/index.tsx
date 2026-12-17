import { useEffect, useState } from 'react';
import { App, Button, Card, Form, Input, InputNumber, Modal, Select, Space, Switch, Table, Tabs, Tag } from 'antd';
import { BellOutlined, CheckOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import ExportPage from '../export';
import { createNotification, fetchNotifications, offlineNotification, readNotification } from '../../api/notification';
import type { CreateNotificationReq, NotificationInfo } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { useAuthStore } from '../../stores/auth';
import { formatTime } from '../../utils/format';
import { fetchNotificationSnapshot, unreadQuery } from '../../utils/notificationQueries';
import { invalidateMyNotifications, invalidateNotifications } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';

const levelColor: Record<string, string> = { info: 'blue', success: 'success', warning: 'warning', error: 'error' };

export default function NotificationPage() {
  const client = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedTab = searchParams.get('tab');
  const navigate = useNavigate();
  const { message } = App.useApp();
  const canManage = useAuthStore(state => state.permissionsReady && state.permCodes.includes('sys:notification:manage'));
  const canExport = useAuthStore(state => state.permissionsReady && state.permCodes.includes('sys:export:manage'));
  const activeTab = requestedTab === 'exports' && canExport || requestedTab === 'manage' && canManage ? requestedTab : 'my';
  const [page, setPage] = useState(1);
  const [adminPage, setAdminPage] = useState(1);
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [form] = Form.useForm<CreateNotificationReq>();
  const myQuery = useQuery({ queryKey: [queryKeys.myNotifications, page, unreadOnly], queryFn: () => fetchNotificationSnapshot({ page, page_size: 20, unread_only: unreadOnly }) });
  useEffect(() => {
    if (!myQuery.isSuccess || !myQuery.isFetchedAfterMount) return;
    const { requestId, unread_count } = myQuery.data;
    client.setQueriesData({ queryKey: unreadQuery.queryKey, exact: true }, { requestId, unread_count });
  }, [client, myQuery.isSuccess, myQuery.isFetchedAfterMount, myQuery.data, myQuery.dataUpdatedAt]);
  const adminQuery = useQuery({ queryKey: [queryKeys.adminNotifications, adminPage], queryFn: () => fetchNotifications({ page: adminPage, page_size: 20 }), enabled: canManage });
  const readMutation = useMutation({ mutationFn: (data: { id?: number; all?: boolean }) => readNotification(data), onSuccess: () => invalidateMyNotifications(client) });
  const createMutation = useMutation({ mutationFn: createNotification, onSuccess: () => { setCreateOpen(false); form.resetFields(); void invalidateNotifications(client); void message.success('通知已发布'); } });
  const offlineMutation = useMutation({ mutationFn: offlineNotification, onSuccess: () => { void invalidateNotifications(client); void message.success('通知已下线'); } });
  const columns = [
    { title: '通知', dataIndex: 'title', render: (_: string, row: NotificationInfo) => <Space><Tag color={levelColor[row.level]}>{row.level}</Tag><span className={row.is_read ? '' : 'table-primary'}>{row.title}</span></Space> },
    { title: '内容', dataIndex: 'content', ellipsis: true },
    { title: '时间', dataIndex: 'publish_at', render: formatTime },
    { title: '状态', key: 'read', render: (_: unknown, row: NotificationInfo) => row.is_read ? <Tag>已读</Tag> : <Tag color="processing">未读</Tag> },
    { title: '操作', key: 'actions', render: (_: unknown, row: NotificationInfo) => <Space>
      {!row.is_read && <Button type="link" icon={<CheckOutlined />} onClick={() => readMutation.mutate({ id: row.id })}>标记已读</Button>}
      {row.link && <Button type="link" onClick={() => navigate(row.link)}>查看</Button>}
    </Space> },
  ];
  const adminColumns = [
    { title: '标题', dataIndex: 'title' }, { title: '内容', dataIndex: 'content', ellipsis: true },
    { title: '受众', key: 'audience', render: (_: unknown, row: NotificationInfo) => row.audience_type + (row.audience_id ? ' #' + row.audience_id : '') },
    { title: '发布时间', dataIndex: 'publish_at', render: formatTime },
    { title: '状态', dataIndex: 'status', render: (value: string) => <Tag color={value === 'published' ? 'success' : 'default'}>{value}</Tag> },
    { title: '操作', key: 'actions', render: (_: unknown, row: NotificationInfo) => row.status === 'published' && <Button type="link" danger disabled={offlineMutation.isPending} onClick={() => offlineMutation.mutate(row.id)}>下线</Button> },
  ];
  return <div className="page-stack">
    <Card className="data-card" title={<Space><BellOutlined />通知中心</Space>} extra={<Space>
      <Button icon={<ReloadOutlined />} aria-label="刷新通知" onClick={() => { void myQuery.refetch(); if (canManage) void adminQuery.refetch(); }} />
      {canManage && <Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>发布通知</Button>}
    </Space>}>
      <Tabs activeKey={activeTab} onChange={key => setSearchParams(key === 'my' ? {} : { tab: key })} items={[
        { key: 'my', label: `我的通知（${myQuery.data?.unread_count ?? 0} 条未读）`, children: <>
          <Space style={{ marginBottom: 16 }}><span>仅看未读</span><Switch checked={unreadOnly} onChange={value => { setUnreadOnly(value); setPage(1); }} /><Button onClick={() => readMutation.mutate({ all: true })} disabled={!myQuery.data?.unread_count}>全部已读</Button></Space>
          <QueryState isPending={myQuery.isPending} error={myQuery.error} onRetry={() => myQuery.refetch()} />
          <Table rowKey="id" dataSource={myQuery.data?.list ?? []} columns={columns} loading={myQuery.isFetching} pagination={{ current: page, pageSize: 20, total: myQuery.data?.total ?? 0, onChange: setPage }} />
        </> },
        ...(canExport ? [{ key: 'exports', label: '导出任务', children: <ExportPage /> }] : []),
        ...(canManage ? [{ key: 'manage', label: '通知管理', children: <>
          <QueryState isPending={adminQuery.isPending} error={adminQuery.error} onRetry={() => adminQuery.refetch()} />
          <Table rowKey="id" dataSource={adminQuery.data?.list ?? []} columns={adminColumns} loading={adminQuery.isFetching} pagination={{ current: adminPage, pageSize: 20, total: adminQuery.data?.total ?? 0, onChange: setAdminPage }} />
        </> }] : []),
      ]} />
    </Card>
    <Modal open={createOpen && canManage} title="发布通知" onCancel={() => { if (!createMutation.isPending) setCreateOpen(false); }}
      onOk={() => form.submit()} confirmLoading={createMutation.isPending} destroyOnHidden>
      <Form form={form} layout="vertical" initialValues={{ level: 'info', audience_type: 'ALL' }} disabled={createMutation.isPending}
        onFinish={values => { if (canManage && !createMutation.isPending) createMutation.mutate(values); }}>
        <Form.Item name="title" label="标题" rules={[{ required: true, max: 128 }]}><Input /></Form.Item>
        <Form.Item name="content" label="内容" rules={[{ required: true, max: 2000 }]}><Input.TextArea rows={4} maxLength={2000} showCount /></Form.Item>
        <Form.Item name="level" label="级别"><Select options={['info','success','warning','error'].map(value => ({ value, label: value }))} /></Form.Item>
        <Form.Item name="link" label="跳转链接" rules={[{ max: 255 }]}><Input placeholder="例如 /sys/notifications?tab=exports" /></Form.Item>
        <Form.Item name="audience_type" label="受众类型"><Select options={['ALL','USER','DEPT','ROLE'].map(value => ({ value, label: value }))} /></Form.Item>
        <Form.Item noStyle shouldUpdate>{() => form.getFieldValue('audience_type') !== 'ALL' && <Form.Item name="audience_id" label="受众 ID" rules={[{ required: true }]}><InputNumber min={1} precision={0} style={{ width: '100%' }} /></Form.Item>}</Form.Item>
      </Form>
    </Modal>
  </div>;
}
