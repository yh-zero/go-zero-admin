import { useState } from 'react';
import { App, Button, Card, Form, Input, Popconfirm, Space, Table } from 'antd';
import { DownloadOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { isCancel } from 'axios';
import { deleteDevice, exportDevices, fetchDevices } from '../../api/device';
import type { DeviceInfo, GetDeviceListReq } from '../../api/device';
import { Auth } from '../../components/Auth';
import { QueryState } from '../../components/QueryState';
import { usePagedQuery } from '../../hooks/usePagedQuery';
import { useTablePagination } from '../../hooks/useTablePagination';
import { captureQueryIdentity, invalidateData, isCurrentIdentity } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';
import { DeviceDialog, type DeviceTarget } from './DeviceDialog';

export default function DevicePage() {
  const { message } = App.useApp();
  const client = useQueryClient();
  const [form] = Form.useForm<GetDeviceListReq>();
  const [params, setParams] = useState<GetDeviceListReq>({ page: 1, page_size: 20 });
  const [target, setTarget] = useState<DeviceTarget | null>(null);
  const list = usePagedQuery({ params, setParams, queryKey: [queryKeys.deviceList, params], queryFn: () => fetchDevices(params) });
  const pagination = useTablePagination(params, setParams, list.data?.total ?? 0);
  const remove = useMutation({
    mutationFn: deleteDevice, onMutate: captureQueryIdentity,
    onSettled: async (_result, error, _record, identity) => {
      // 删除冲突后刷新列表，由用户核对新版，不能自动使用新版本重试。
      if (!identity || error && !(error instanceof ApiError && [404, 409].includes(error.code))) return;
      await invalidateData(client, [queryKeys.deviceList, queryKeys.deviceDetail], { identity });
      if (!error && isCurrentIdentity(identity)) void message.success('设备已删除');
    },
  });
  const download = useMutation({
    mutationFn: exportDevices, onMutate: captureQueryIdentity,
    onSuccess: (blob, _keyword, identity) => {
      if (!isCurrentIdentity(identity)) return;
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = 'devices.csv';
      link.click();
      URL.revokeObjectURL(url);
    },
    onError: (error, _keyword, identity) => {
      if (identity && isCurrentIdentity(identity) && !isCancel(error) && !(error instanceof ApiError)) {
        void message.error('设备导出失败，请重试');
      }
    },
  });
  const busy = list.isFetching || remove.isPending;
  return <div className="page-stack">
    <Card className="filter-card">
      <Form form={form} name="device-filter" className="filter-form" layout="inline"
        onFinish={({ keyword }) => setParams({ page: 1, page_size: params.page_size, keyword: keyword?.trim() || undefined })}>
        <Form.Item label="关键字" name="keyword"><Input placeholder="资产编号或设备名称" allowClear maxLength={128} /></Form.Item>
        <Form.Item><Space>
          <Button type="primary" htmlType="submit">查询</Button>
          <Button onClick={() => { form.resetFields(); setParams({ page: 1, page_size: 20 }); }}>重置</Button>
          <Button icon={<ReloadOutlined />} loading={list.isFetching} onClick={() => void list.refetch()}>刷新</Button>
        </Space></Form.Item>
      </Form>
    </Card>
    <Card className="data-card" title="设备列表" extra={<Space>
      <Auth code="sys:device:export">
        <Button icon={<DownloadOutlined />} loading={download.isPending} disabled={busy || list.isError}
          onClick={() => download.mutate(params.keyword)}>导出 CSV</Button>
      </Auth>
      <Auth code="sys:device:create">
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setTarget({ mode: 'create' })}>新增设备</Button>
      </Auth>
    </Space>}>
      <QueryState isPending={list.isPending} error={list.error} onRetry={() => list.refetch()} />
      {list.isSuccess && <Table<DeviceInfo> rowKey="id" dataSource={list.data.list} pagination={pagination} scroll={{ x: 900 }}
        columns={[
          { title: '资产编号', dataIndex: 'asset_code', ellipsis: true },
          { title: '设备名称', dataIndex: 'name', ellipsis: true },
          { title: '部门 ID', dataIndex: 'dept_id', width: 120 },
          { title: '归属人 ID', dataIndex: 'owner_id', width: 120 },
          { title: '版本', dataIndex: 'version', width: 90 },
          { title: '操作', key: 'actions', width: 210, fixed: 'right', render: (_, record) => <Space size="small">
            <Button type="link" size="small" onClick={() => setTarget({ mode: 'detail', id: record.id })}>详情</Button>
            <Auth code="sys:device:update">
              <Button type="link" size="small" disabled={busy} onClick={() => setTarget({ mode: 'update', id: record.id })}>编辑</Button>
            </Auth>
            <Auth code="sys:device:delete">
              <Popconfirm title={`删除设备“${record.name}”？`} description="删除后资产编号仍会保留。"
                onConfirm={() => { if (!busy) remove.mutate(record); }} okButtonProps={{ disabled: busy }}>
                <Button type="link" size="small" danger disabled={busy}>删除</Button>
              </Popconfirm>
            </Auth>
          </Space> },
        ]} />}
    </Card>
    {target && <DeviceDialog target={target} onClose={() => setTarget(null)} />}
  </div>;
}
