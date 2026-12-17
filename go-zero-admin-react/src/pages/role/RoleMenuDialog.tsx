import { useMemo, useRef, useState } from 'react';
import { Alert, App, Button, ConfigProvider, Modal, Typography } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { QueryClient } from '@tanstack/react-query';
import { fetchRoleAuthorization, fetchRoleMenus, updateRoleMenus } from '../../api/role';
import type { ListResult, MenuInfo, UpdateRoleMenusReq } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { invalidateRoleData } from '../../utils/queryInvalidation';
import { RolePermissionTable } from './RolePermissionTable';
import { RoleMenuImpactPreview } from './RoleMenuImpactPreview';
import { groupRolePermissions, togglePermission } from './rolePermissions';
import styles from './RolePermissions.module.css';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';

interface Props { id: number; onClose: () => void }

function permissionDataReady(client: QueryClient, id: number): boolean {
  const role = client.getQueryState<Awaited<ReturnType<typeof fetchRoleAuthorization>>>([queryKeys.role, id, 'authorization']);
  const menus = client.getQueryState<ListResult<MenuInfo>>([queryKeys.roleMenuOptions]);
  return role?.status === 'success' && role.fetchStatus === 'idle' && !role.isInvalidated && role.data?.role.id === id
    && menus?.status === 'success' && menus.fetchStatus === 'idle' && !menus.isInvalidated && !!menus.data;
}

export function RoleMenuDialog({ id, onClose }: Props) {
  return <RolePermissionSession key={id} id={id} onClose={onClose} />;
}

function RolePermissionSession({ id, onClose }: Props) {
  const [baseline, setBaseline] = useState<Awaited<ReturnType<typeof fetchRoleAuthorization>>>();
  const [selection, setSelection] = useState<number[]>();
  const submitting = useRef(false);
  const { message } = App.useApp();
  const client = useQueryClient();
  const role = useQuery({ queryKey: [queryKeys.role, id, 'authorization'], queryFn: () => fetchRoleAuthorization(id) });
  const menus = useQuery({ queryKey: [queryKeys.roleMenuOptions], queryFn: fetchRoleMenus });
  const available = role.isSuccess && menus.isSuccess && role.fetchStatus === 'idle' && menus.fetchStatus === 'idle' && role.data.role.id === id;
  if (!baseline && available) setBaseline(role.data);
  const previousIds = baseline?.role.menu_ids ?? [];
  const impact = baseline?.impact;
  const checkedIds = selection ?? previousIds;
  const checkedSet = new Set(checkedIds);
  const groups = useMemo(() => groupRolePermissions(menus.data?.list ?? []), [menus.data]);
  const unknownCount = [...checkedSet].filter(menuId => !groups.resourceIds.has(menuId)).length;
  const save = useMutation({
    mutationFn: (values: UpdateRoleMenusReq) => updateRoleMenus(id, values),
    onSuccess: async () => {
      await invalidateRoleData(client);
      message.success('功能授权已更新'); onClose();
    },
    onSettled: () => { submitting.current = false; },
  });
  const latestIds = new Set(role.data?.role.menu_ids);
  const baselineChanged = !!baseline && role.isSuccess && (role.data.impact.snapshot !== baseline.impact.snapshot ||
    latestIds.size !== previousIds.length || previousIds.some(menuId => !latestIds.has(menuId)));
  const conflict = baselineChanged || save.error instanceof ApiError && save.error.code === 409;
  const disabled = !baseline || !available || save.isPending || conflict;
  const reloadAuthorization = async () => {
    const latest = await role.refetch();
    if (latest.isSuccess && latest.data.role.id === id) {
      setBaseline(latest.data);
      setSelection(undefined);
      save.reset();
    }
  };
  const onSave = () => {
    if (submitting.current || save.isPending || conflict) return;
    if (!available || !impact || !permissionDataReady(client, id)) { message.info('授权数据尚未就绪，请等待加载完成后保存。'); return; }
    submitting.current = true;
    save.mutate({ menu_ids: checkedIds, expected_menu_ids: previousIds, expected_impact_snapshot: impact.snapshot });
  };
  const onToggle = (menuId: number, checked: boolean) => {
    if (disabled || !impact || submitting.current || !permissionDataReady(client, id)) return;
    setSelection(current => togglePermission(current ?? previousIds, menuId, checked));
  };
  return <Modal open width={1000} title={`功能授权${role.data ? ` · ${role.data.role.name}` : ''}`}
    onCancel={() => { if (!submitting.current) onClose(); }} onOk={onSave} okText="保存授权"
    // 保存后弹窗会立即卸载，避免按钮波纹延迟清理已移除的节点。
    footer={buttons => <ConfigProvider wave={{ disabled: true }}>{buttons}</ConfigProvider>}
    confirmLoading={save.isPending} okButtonProps={{ disabled }}
    cancelButtonProps={{ disabled: save.isPending }} closable={!save.isPending} keyboard={!save.isPending} mask={{ closable: !save.isPending }}>
    <div className="page-stack">
      <QueryState isPending={role.isPending || menus.isPending} error={role.error ?? menus.error}
        onRetry={() => { if (!submitting.current) { void role.refetch(); void menus.refetch(); } }} />
      <Alert type="info" showIcon title="目录入口、页面入口和操作权限独立勾选"
        description="每个资源独立授权。保存后，该角色会获得所选资源关联的接口权限。" />
      {conflict && <Alert type="warning" showIcon title="角色授权已被其他管理员修改"
        description="本次修改未保存。加载最新授权会丢弃当前选择，之后可重新勾选并保存。"
        action={<Button loading={role.isFetching} onClick={() => void reloadAuthorization()}>加载最新授权</Button>} />}
      {(role.isError || menus.isError) && <Alert type="warning" showIcon title="授权数据暂时不可用，当前选择已保留。请重新加载后再保存。" />}
      {role.isSuccess && menus.isSuccess && baseline && !baselineChanged && <>
        <RoleMenuImpactPreview impact={baseline.impact} menus={menus.data.list} previous={previousIds}
          selected={checkedSet} roleCode={baseline.role.code} enabled={baseline.role.status === 1} />
        {unknownCount > 0 && <Alert type="warning" showIcon title={`有 ${unknownCount} 项既有授权未包含在当前资源列表中`}
          description="这些授权在保存时会原样保留，不受下方勾选影响。" />}
        <div className={styles.summary}><Typography.Text strong>页面入口与操作权限</Typography.Text>
          <Typography.Text type="secondary">已选 {checkedSet.size} 项{unknownCount > 0 ? `（含 ${unknownCount} 项保留授权）` : ''}
            {role.isFetching || menus.isFetching ? ' · 正在刷新，暂不可编辑或保存' : ''}</Typography.Text></div>
        <RolePermissionTable groups={groups} checkedIds={checkedSet} disabled={disabled} onToggle={onToggle} />
      </>}
    </div>
  </Modal>;
}
