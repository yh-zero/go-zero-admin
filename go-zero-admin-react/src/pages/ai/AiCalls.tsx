import { useEffect, useState } from 'react';
import { Button, Card, Descriptions, Drawer, Form, Input, Segmented, Select, Space, Table, Tag, Tooltip, Typography } from 'antd';
import { CheckCircleOutlined, ClockCircleOutlined, CloudServerOutlined, HistoryOutlined, LineChartOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLocation } from 'react-router-dom';
import { fetchAiCalls } from '../../api/ai';
import type { AiCall, AiCallsQuery, AiCallsResp } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { correctPageParams } from '../../hooks/usePagedQuery';
import { useTablePagination } from '../../hooks/useTablePagination';
import { formatTime } from '../../utils/format';
import { queryKeys } from '../../utils/queryKeys';
import { captureQueryIdentity } from '../../utils/queryInvalidation';
import { AiAccess, AppIcon, Heading } from './AiShared';
import { errorHint, platforms, requestIdPattern, statuses } from './aiLabels';
import styles from './ai.module.css';

const colors = { succeeded: 'success', failed: 'error', timeout: 'warning', running: 'processing', cancelled: 'default', unknown: 'warning' };
const seconds = (ms: number) => (ms / 1000).toFixed(2);
const renderTokens = (tokens: number | null) => tokens == null ? '未知' : tokens.toLocaleString();

export default function AiCalls() {
  return <AiAccess code="ai:call:list"><Calls /></AiAccess>;
}

function Metrics({ data }: { data?: AiCallsResp }) {
  const { total, summary } = data ?? {};
  const unknown = summary?.unknown_tokens ?? 0;
  return <div className={styles.metrics}>
    <div className={styles.summary}><div>调用次数<strong>{total?.toLocaleString() ?? '—'} <small>次</small></strong></div>
      <span className={styles.icon}><LineChartOutlined /></span></div>
    <div className={styles.summary}><div>业务成功率<strong>{summary && total ? (summary.succeeded * 100 / total).toFixed(1) + '%' : '—'}</strong></div>
      <span className={styles.icon}><CheckCircleOutlined /></span></div>
    <div className={styles.summary}><div>平均耗时<strong>{summary && total ? seconds(summary.avg_latency_ms) : '—'} <small>s</small></strong></div>
      <span className={styles.icon}><ClockCircleOutlined /></span></div>
    <Tooltip title={unknown ? '有 ' + unknown + ' 条记录的用量未知，合计仅包含已上报的用量。' : ''}>
      <div className={styles.summary}><div>{unknown > 0 ? '已知 Token 用量' : 'Token 用量'}
        <strong>{summary && total !== unknown ? renderTokens(summary.tokens) : unknown ? '未知' : summary ? '0' : '—'}</strong></div>
        <span className={styles.icon}><CloudServerOutlined /></span></div>
    </Tooltip>
  </div>;
}

function Calls() {
  const { state } = useLocation();
  const client = useQueryClient();
  const [selection] = useState(() => {
    if (typeof state?.selection !== 'string') return;
    const key = [queryKeys.aiCallSelection, state.selection, captureQueryIdentity()];
    return { key, id: client.getQueryData<string>(key) };
  });
  useEffect(() => {
    if (selection) client.removeQueries({ queryKey: selection.key, exact: true });
  }, [client, selection]);
  const requestId = selection?.id;
  const [filters, setFilters] = useState<AiCallsQuery>({ page: 1, page_size: 20, days: requestId ? 30 : 1, request_id: requestId });
  const [form] = Form.useForm<AiCallsQuery>();
  const [detailId, setDetailId] = useState<number>();
  const query = useQuery({ queryKey: [queryKeys.aiCalls, filters], queryFn: () => fetchAiCalls(filters), staleTime: 0, gcTime: 0 });
  const data = query.isSuccess ? query.data : undefined;
  const pagination = useTablePagination(filters, setFilters, data?.total ?? 0);
  const detail = data?.list.find(call => call.id === detailId);
  if (data && !query.isFetching) {
    const corrected = correctPageParams(filters, data.total);
    if (corrected !== filters) setFilters(corrected);
  }
  return <div className="page-stack">
    <Heading icon={<HistoryOutlined />} title="调用记录" description="查看各应用的调用状态、耗时与用量" actions={
      <Segmented className={styles.period} value={filters.days} options={[{ label: '今天', value: 1 }, { label: '近 7 天', value: 7 }, { label: '近 30 天', value: 30 }]}
        onChange={days => setFilters(current => ({ ...current, page: 1, days: days as AiCallsQuery['days'] }))} />
    } />
    <Metrics data={data} />
    <Card className={'data-card ' + styles.calls}>
      <Form form={form} className={styles.filters + ' ' + styles.callFilters} initialValues={{ request_id: requestId }}
        onFinish={values => setFilters({ ...values, request_id: values.request_id?.trim() || undefined,
          keyword: values.keyword?.trim(), days: filters.days, page: 1, page_size: filters.page_size })}>
        <Form.Item name="request_id" rules={[{ pattern: requestIdPattern, transform: value => value?.trim(), message: '请输入完整的 UUID' }]}>
          <Input allowClear placeholder="精确匹配请求标识" prefix={<SearchOutlined />} />
        </Form.Item>
        <Form.Item name="keyword"><Input allowClear placeholder="搜索用户" maxLength={64} prefix={<SearchOutlined />} /></Form.Item>
        <Form.Item name="app_id"><Select allowClear placeholder="全部应用" showSearch={{ optionFilterProp: 'label' }}
          options={data?.apps.map(app => ({ label: app.name, value: app.id }))} /></Form.Item>
        <Form.Item name="dept_id"><Select allowClear placeholder="全部部门" showSearch={{ optionFilterProp: 'label' }}
          options={data?.departments.map(dept => ({ label: dept.name, value: dept.id }))} /></Form.Item>
        <Form.Item name="status"><Select allowClear placeholder="全部状态"
          options={Object.entries(statuses).map(([value, label]) => ({ value, label }))} /></Form.Item>
        <Form.Item><Space><Button htmlType="submit" type="primary">查询</Button>
          <Button onClick={() => {
            form.resetFields();
            form.setFieldValue('request_id', '');
            setFilters({ page: 1, page_size: 20, days: filters.days });
          }}>重置</Button>
          <Button type="text" aria-label="刷新记录" icon={<ReloadOutlined />} loading={query.isFetching}
            onClick={() => void query.refetch()} /></Space></Form.Item>
      </Form>
      <QueryState isPending={query.isPending} error={query.error} onRetry={() => query.refetch()} />
      {filters.request_id && data?.total === 0 && <p className={styles.hint}>在当前日期、部门和其他筛选条件内未找到此请求。可核对筛选条件或联系管理员。</p>}
      {data && <Table<AiCall> rowKey="id" dataSource={data.list} scroll={{ x: 1030 }}
        pagination={{ ...pagination, showTotal: count => '共 ' + count.toLocaleString() + ' 条' }}
        columns={[
          { title: '调用时间', key: 'time', width: filters.days === 1 ? 110 : 150, render: (_, call) =>
            <span title={formatTime(call.created_at)}>{formatTime(call.created_at).slice(filters.days === 1 ? 11 : 5)}</span> },
          { title: '用户', dataIndex: 'username', ellipsis: true },
          { title: '部门', dataIndex: 'dept_name', ellipsis: true, render: name => name || '—' },
          { title: '应用', key: 'app', width: 190, render: (_, call) => <div className={styles.appName}><AppIcon app={call} />{call.app_name}</div> },
          { title: '平台', key: 'platform', render: (_, call) => platforms[call.platform] },
          { title: '耗时', key: 'latency', render: (_, call) => seconds(call.latency_ms) + ' s' },
          { title: 'Token', dataIndex: 'tokens', render: renderTokens },
          { title: '状态', key: 'status', render: (_, call) => <Tag color={colors[call.status]}>{statuses[call.status]}</Tag> },
          { title: '操作', key: 'actions', width: 72, fixed: 'right', render: (_, call) =>
            <Button type="link" size="small" onClick={() => setDetailId(call.id)}>详情</Button> },
        ]} />}
    </Card>
    <Drawer title="调用详情" open={!!detail} onClose={() => setDetailId(undefined)}>
      {detail && <Descriptions column={1} items={[
        { label: '请求标识', children: <Typography.Text copyable>{detail.request_id}</Typography.Text> },
        { label: '会话编号', children: detail.thread_id || '—' },
        { label: '调用时间', children: formatTime(detail.created_at) },
        { label: '用户', children: detail.username }, { label: '部门', children: detail.dept_name || '—' },
        { label: '应用', children: detail.app_name }, { label: '平台', children: platforms[detail.platform] },
        { label: '耗时', children: detail.latency_ms + ' ms' },
        { label: 'Token 用量', children: renderTokens(detail.tokens) },
        { label: '状态', children: statuses[detail.status] }, { label: '错误码', children: detail.error_code || '—' },
        ...(detail.error_code ? [{ label: '排查建议', children: errorHint(detail.error_code) }] : []),
      ]} />}
    </Drawer>
  </div>;
}
