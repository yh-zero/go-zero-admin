import { useState } from 'react';
import { App, Button, Card, Form, Input, Popconfirm, Select, Space, Table } from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { deleteDict, fetchDicts, type DictTarget } from '../../api/dict';
import type { DictInfo, GetDictListReq } from '../../api/types';
import { Auth } from '../../components/Auth';
import { QueryState } from '../../components/QueryState';
import { StatusTag } from '../../components/StatusTag';
import { usePagedQuery } from '../../hooks/usePagedQuery';
import { formatTime } from '../../utils/format';
import { statusOptions } from '../../utils/formOptions';
import { DictDetails } from './DictDetails';
import { DictForm } from './DictForm';
import { queryKeys } from '../../utils/queryKeys';
import { captureQueryIdentity, invalidateDictData } from '../../utils/queryInvalidation';
import { useTablePagination } from '../../hooks/useTablePagination';

export default function DictPage() {
  const { message } = App.useApp();
  const [filters, setFilters] = useState<GetDictListReq>({ page: 1, page_size: 20 });
  const [editing, setEditing] = useState<DictTarget | 'new' | null>(null);
  const [detail, setDetail] = useState<DictTarget | null>(null);
  const [filterForm] = Form.useForm<GetDictListReq>();
  const queryClient = useQueryClient();
  const query = usePagedQuery({ params: filters, setParams: setFilters, queryKey: [queryKeys.dicts, 'list', filters], queryFn: () => fetchDicts(filters) });
  const pagination = useTablePagination(filters, setFilters, query.data?.total ?? 0);
  const remove = useMutation({ mutationFn: deleteDict, onMutate: captureQueryIdentity, onSuccess: async (_result, _id, identity) => {
    if (!await invalidateDictData(queryClient, identity)) return;
    message.success('字典已删除');
  } });

  return <div className="page-stack">
    <Card className="filter-card">
      <Form name="dict-filter" className="filter-form" form={filterForm} layout="inline" onFinish={(values) => setFilters({ ...values, page: 1, page_size: filters.page_size })}>
        <Form.Item name="name" label="名称"><Input allowClear placeholder="搜索字典名称" /></Form.Item>
        <Form.Item name="code" label="编码"><Input allowClear placeholder="搜索字典编码" /></Form.Item>
        <Form.Item name="status" label="状态"><Select className="filter-select" allowClear placeholder="全部" options={statusOptions} /></Form.Item>
        <Form.Item><Space><Button type="primary" htmlType="submit">查询</Button><Button onClick={() => { filterForm.resetFields(); setFilters({ page: 1, page_size: 20 }); }}>重置</Button>
          <Button icon={<ReloadOutlined />} loading={query.isFetching} onClick={() => { void query.refetch(); }}>刷新</Button></Space></Form.Item>
      </Form>
    </Card>
    <Card className="data-card" title="字典列表"
      extra={<Auth code="sys:dict:add"><Button type="primary" icon={<PlusOutlined />} onClick={() => setEditing('new')}>新增字典</Button></Auth>}>
      <QueryState isPending={query.isPending} error={query.error} onRetry={() => { void query.refetch(); }} />
      {!query.isPending && !query.error && <Table<DictInfo> rowKey="id" dataSource={query.data?.list ?? []} scroll={{ x: 1000 }}
        pagination={pagination} columns={[
          { title: '名称', dataIndex: 'name', width: 160, render: (value: string) => <span className="table-primary">{value}</span> },
          { title: '编码', dataIndex: 'code', width: 160, render: (value: string) => <span className="code-text">{value}</span> },
          { title: '描述', dataIndex: 'description', ellipsis: true },
          { title: '字典项', key: 'items', width: 90, render: (_, record) => record.items?.length ?? 0 },
          { title: '状态', dataIndex: 'status', width: 90, render: (status: number) => <StatusTag status={status} /> },
          { title: '更新时间', dataIndex: 'updated_at', width: 170, render: formatTime },
          { title: '操作', key: 'actions', fixed: 'right', width: 210, render: (_, record) => <Space size="small">
            <Button type="link" size="small" onClick={() => setDetail({ id: record.id, code: record.code })}>详情</Button>
            <Auth code="sys:dict:edit"><Button type="link" size="small" onClick={() => setEditing({ id: record.id, code: record.code })}>编辑</Button></Auth>
            <Auth code="sys:dict:delete"><Popconfirm title={`删除字典“${record.name}”？`} description="字典及其字典项将不再出现在列表中。"
              onConfirm={() => remove.mutate(record.id)} okButtonProps={{ loading: remove.isPending }}><Button type="link" size="small" danger disabled={remove.isPending}>删除</Button></Popconfirm></Auth>
          </Space> },
        ]} />}
    </Card>
    {editing && <DictForm target={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    <DictDetails target={detail} onClose={() => setDetail(null)} />
  </div>;
}
