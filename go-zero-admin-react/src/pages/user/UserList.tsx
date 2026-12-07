import { useState } from 'react';
import { App, Button, Card, Form, Input, Popconfirm, Select, Space, Table } from 'antd';
import { DownloadOutlined, PlusOutlined, ReloadOutlined, UploadOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { deleteUser, fetchUsers } from '../../api/user';
import { fetchDeptTree } from '../../api/dept';
import { createExportTask } from '../../api/export';
import type { GetUserListReq, UserInfo } from '../../api/types';
import { Auth } from '../../components/Auth';
import { QueryState } from '../../components/QueryState';
import { StatusTag } from '../../components/StatusTag';
import { usePagedQuery } from '../../hooks/usePagedQuery';
import { invalidateUserData } from '../../utils/queryInvalidation';
import { statusOptions } from '../../utils/formOptions';
import { UserDetails } from './UserDetails';
import { UserEditor } from './UserEditor';
import { ResetPasswordDialog } from './ResetPasswordDialog';
import { UserImportDialog } from './UserImportDialog';
import { UserPermissionsDrawer } from './UserPermissionsDrawer';
import { useAuthStore } from '../../stores/auth';
import { queryKeys } from '../../utils/queryKeys';
import { useTablePagination } from '../../hooks/useTablePagination';

export default function UserList() {
  const [filterForm] = Form.useForm<GetUserListReq>();
  const { message } = App.useApp();
  const [params, setParams] = useState<GetUserListReq>({ page: 1, page_size: 20 });
  const [editor, setEditor] = useState<{ id?: number } | null>(null);
  const [detailId, setDetailId] = useState<number | null>(null);
  const [resetTarget, setResetTarget] = useState<UserInfo | null>(null);
  const departmentVersion = useAuthStore(state => state.departmentVersion);
  const [importContext, setImportContext] = useState<number | null>(null);
  const [exporting, setExporting] = useState(false);
  const [permissionsTarget, setPermissionsTarget] = useState<{ user: UserInfo; context: number } | null>(null);
  const client = useQueryClient();
  const users = usePagedQuery({ params, setParams, queryKey: [queryKeys.users, params], queryFn: () => fetchUsers(params) });
  const pagination = useTablePagination(params, setParams, users.data?.total ?? 0);
  const departments = useQuery({ queryKey: [queryKeys.depts, {}], queryFn: () => fetchDeptTree() });
  const remove = useMutation({
    mutationFn: deleteUser,
    onSuccess: async () => { await invalidateUserData(client); message.success('用户已删除'); },
  });
  const submitFilters = (values: GetUserListReq) => setParams({ ...values, page: 1, page_size: params.page_size });
  const exportUsers = async () => {
    setExporting(true);
    try {
      await createExportTask({ type: 'users', params: JSON.stringify({ username: params.username, nickname: params.nickname, dept_id: params.dept_id, status: params.status }) });
      void message.success('导出任务已创建，可在通知中心查看');
    } finally { setExporting(false); }
  };

  return <div className="page-stack">
    <Card className="filter-card"><Form name="user-filter" className="filter-form" form={filterForm} layout="inline" onFinish={submitFilters}>
      <Form.Item name="username" label="用户名"><Input allowClear placeholder="搜索用户名" /></Form.Item>
      <Form.Item name="nickname" label="昵称"><Input allowClear placeholder="搜索昵称" /></Form.Item>
      <Form.Item name="dept_id" label="部门"><Select className="filter-select" allowClear placeholder="全部部门" popupMatchSelectWidth={false}
        options={departments.data?.list.map((dept) => ({ label: dept.name, value: dept.id }))} showSearch optionFilterProp="label" /></Form.Item>
      <Form.Item name="status" label="状态"><Select className="filter-select" allowClear placeholder="全部" options={statusOptions} /></Form.Item>
      <Form.Item><Space><Button type="primary" htmlType="submit">查询</Button><Button onClick={() => {
        filterForm.resetFields(); setParams({ page: 1, page_size: params.page_size });
      }}>重置</Button><Button aria-label="刷新用户列表" icon={<ReloadOutlined />} onClick={() => void users.refetch()} /></Space></Form.Item>
    </Form></Card>
    <Card className="data-card" title="用户列表" extra={<Auth code="sys:user:add">
      <Space wrap>
        <Auth code="sys:user:import"><Button icon={<UploadOutlined />} onClick={() => setImportContext(departmentVersion)}>
          批量导入
        </Button></Auth>
        <Auth code="sys:export:manage"><Button data-testid="user-export-button" icon={<DownloadOutlined />} loading={exporting} onClick={() => void exportUsers()}>导出</Button></Auth>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setEditor({})}>新增用户</Button>
      </Space>
    </Auth>}>
      <QueryState isPending={users.isPending} error={users.error} onRetry={() => void users.refetch()} />
      <Table<UserInfo> rowKey="id" dataSource={users.data?.list ?? []} loading={users.isFetching} scroll={{ x: 1100 }}
        pagination={pagination} columns={[
          { title: '用户名', dataIndex: 'username', key: 'username', render: (value: string, row) => <Button type="link" className="table-primary" onClick={() => setDetailId(row.id)}>{value}</Button> },
          { title: '昵称', dataIndex: 'nickname', key: 'nickname', render: (value: string) => value || '—' },
          { title: '真实姓名', dataIndex: 'real_name', key: 'real_name', render: (value: string) => value || '—' },
          { title: '邮箱', dataIndex: 'email', key: 'email', render: (value: string) => value || '—' },
          { title: '手机号', dataIndex: 'phone', key: 'phone', render: (value: string) => value || '—' },
          { title: '状态', dataIndex: 'status', key: 'status', render: (status: number) => <StatusTag status={status} /> },
          { title: '操作', key: 'actions', width: 350, render: (_, row) => <Space wrap>
            <Button type="link" onClick={() => setDetailId(row.id)}>详情</Button>
            <Auth code="sys:user:permissions"><Button type="link"
              onClick={() => setPermissionsTarget({ user: row, context: departmentVersion })}>查看权限</Button></Auth>
            <Auth code="sys:user:edit"><Button type="link" onClick={() => setEditor({ id: row.id })}>编辑</Button></Auth>
            <Auth code="sys:user:reset-password"><Button type="link" onClick={() => setResetTarget(row)}>重置密码</Button></Auth>
            <Auth code="sys:user:delete"><Popconfirm title={`确认删除用户 ${row.username}？`} description="删除后该用户将从列表移除。"
              onConfirm={() => remove.mutateAsync(row.id).catch(() => undefined)} okButtonProps={{ loading: remove.isPending }}>
              <Button danger type="link" disabled={remove.isPending}>删除</Button>
            </Popconfirm></Auth>
          </Space> },
        ]} />
    </Card>
    {editor && <UserEditor key={editor.id ?? 'new'} id={editor.id} depts={departments.data?.list ?? []} onClose={() => setEditor(null)} />}
    {detailId !== null && <UserDetails id={detailId} onClose={() => setDetailId(null)} />}
    {permissionsTarget?.context === departmentVersion && <Auth code="sys:user:permissions">
      <UserPermissionsDrawer key={permissionsTarget.user.id} user={permissionsTarget.user} onClose={() => setPermissionsTarget(null)} />
    </Auth>}
    {importContext === departmentVersion && <Auth code="sys:user:add"><Auth code="sys:user:import">
      <UserImportDialog departments={departments.data?.list ?? []} onClose={() => setImportContext(null)} />
    </Auth></Auth>}
    {resetTarget && <ResetPasswordDialog user={resetTarget} onClose={() => setResetTarget(null)} />}
  </div>;
}
