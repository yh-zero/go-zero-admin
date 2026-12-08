import { useState } from 'react';
import { App, Button, Card, Form, Input, Modal, Select, Space, Table, Tag } from 'antd';
import { DownloadOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { isCancel } from 'axios';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createExportTask, downloadExportTask, fetchExportTasks } from '../../api/export';
import type { CreateExportTaskReq, ExportTaskInfo } from '../../api/types';
import { Auth } from '../../components/Auth';
import { QueryState } from '../../components/QueryState';
import { formatTime } from '../../utils/format';
import { ApiError } from '../../utils/response';

const statusText: Record<string, string> = { pending: '等待执行', running: '执行中', succeeded: '已完成', failed: '失败' };
const statusColor: Record<string, string> = { pending: 'default', running: 'processing', succeeded: 'success', failed: 'error' };

export default function ExportPage() {
  const client = useQueryClient();
  const { message } = App.useApp();
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState<string>();
  const [createOpen, setCreateOpen] = useState(false);
  const [form] = Form.useForm<CreateExportTaskReq>();
  const query = useQuery({ queryKey: ['export-tasks', page, status], queryFn: () => fetchExportTasks({ page, page_size: 20, status }),
    refetchInterval: current => current.state.data?.list.some(item => item.status === 'pending' || item.status === 'running') ? 2000 : false });
  const invalidate = () => { void client.invalidateQueries({ queryKey: ['export-tasks'] }); void client.invalidateQueries({ queryKey: ['my-notifications'] }); void client.invalidateQueries({ queryKey: ['notification-unread'] }); };
  const createMutation = useMutation({ mutationFn: createExportTask, onSuccess: () => { setCreateOpen(false); form.resetFields(); invalidate(); void message.success('导出任务已创建，可稍后下载'); } });
  const download = useMutation({
    mutationFn: async (row: ExportTaskInfo) => {
      const blob = await downloadExportTask(row.id);
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = url; anchor.download = row.result_name || `export-${row.id}.csv`;
      document.body.appendChild(anchor); anchor.click(); anchor.remove(); URL.revokeObjectURL(url);
    },
    onError: error => {
      if (!isCancel(error)) void message.error(error instanceof ApiError ? error.message : '文件下载失败，请重试');
    },
  });
  return <div className="page-stack">
    <Card className="filter-card"><Space wrap>
      <Select allowClear placeholder="任务状态" value={status} onChange={value => { setStatus(value); setPage(1); }} options={Object.entries(statusText).map(([value, label]) => ({ value, label }))} />
      <Button icon={<ReloadOutlined />} aria-label="刷新导出任务" onClick={() => void query.refetch()} />
      <Auth code="sys:export:manage"><Button type="primary" icon={<PlusOutlined />} onClick={() => setCreateOpen(true)}>创建导出任务</Button></Auth>
    </Space></Card>
    <Card className="data-card" title="异步导出任务" extra={<span className="app-card-hint">用户导入请在用户管理中操作</span>}>
      <QueryState isPending={query.isPending} error={query.error} onRetry={() => query.refetch()} />
      <Table<ExportTaskInfo> rowKey="id" dataSource={query.data?.list ?? []} loading={query.isFetching} pagination={{ current: page, pageSize: 20, total: query.data?.total ?? 0, onChange: setPage }} columns={[
        { title: '任务', dataIndex: 'id', render: (value: number, row) => <span>#{value} {row.type === 'users' ? '用户' : '审计日志'}</span> },
        { title: '状态', dataIndex: 'status', render: (value: string) => <Tag color={statusColor[value]}>{statusText[value] ?? value}</Tag> },
        { title: '结果行数', dataIndex: 'total_rows' },
        { title: '错误', dataIndex: 'error', ellipsis: true, render: (value: string) => value || '—' },
        { title: '创建时间', dataIndex: 'created_at', render: formatTime },
        { title: '完成时间', dataIndex: 'completed_at', render: (value: number) => value ? formatTime(value) : '—' },
        { title: '操作', key: 'actions', render: (_, row) => row.status === 'succeeded' ? <Button type="link" icon={<DownloadOutlined />} onClick={() => download.mutate(row)}>下载</Button> : <span className="app-secondary-text">{row.status === 'failed' ? '可重新创建任务' : '请等待完成'}</span> },
      ]} />
    </Card>
    <Modal open={createOpen} title="创建导出任务" onCancel={() => setCreateOpen(false)} onOk={() => form.submit()} confirmLoading={createMutation.isPending} destroyOnHidden>
      <Form form={form} layout="vertical" initialValues={{ type: 'users', params: '{}' }} onFinish={values => createMutation.mutate(values)}>
        <Form.Item name="type" label="导出类型" rules={[{ required: true }]}><Select options={[{ value: 'users', label: '用户列表' }, { value: 'audit', label: '审计日志' }]} /></Form.Item>
        <Form.Item name="params" label="筛选 JSON" extra="用户支持 username、nickname、dept_id、status；审计支持 module、action、username、result 等字段。" rules={[{ validator: async (_, value) => { if (!value) return; try { JSON.parse(value); } catch { throw new Error('请输入合法 JSON'); } } }]}><Input.TextArea rows={6} maxLength={4096} /></Form.Item>
      </Form>
    </Modal>
  </div>;
}
