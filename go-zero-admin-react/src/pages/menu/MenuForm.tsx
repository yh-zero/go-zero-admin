import { useMemo, useState } from 'react';
import { Alert, App, Button, Form, Modal } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createMenu, fetchMenu, updateMenu } from '../../api/menu';
import type { CreateMenuReq, MenuInfo, UpdateMenuReq } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { useFormDraft } from '../../hooks/useFormDraft';
import { captureQueryIdentity, invalidateMenuData } from '../../utils/queryInvalidation';
import { MenuFields } from './MenuFields';
import { PermissionFields } from './PermissionFields';
import { queryKeys } from '../../utils/queryKeys';
import { ApiError } from '../../utils/response';
import { buildMenuEditPatch } from '../../utils/resourceEditPatch';

export interface MenuEditorState { id: number | null; kind: 'navigation' | 'permission'; parentId?: number }
interface Props { editor: MenuEditorState; resources: MenuInfo[]; resourcesReady: boolean; onClose: () => void }

const defaults: CreateMenuReq = {
  parent_id: 0, title: '', name: '', type: 2, path: '', component: '', perm_code: '',
  icon: '', sort: 0, visible: true, status: 1, api_ids: [],
};

function editableValues(menu: Awaited<ReturnType<typeof fetchMenu>>): CreateMenuReq {
  return { parent_id: menu.parent_id, title: menu.title, name: menu.name, type: menu.type,
    path: menu.path, component: menu.component, perm_code: menu.perm_code, icon: menu.icon,
    sort: menu.sort, visible: menu.visible, status: menu.status, api_ids: menu.api_ids };
}

export function MenuForm({ editor, resources, resourcesReady, onClose }: Props) {
  const [form] = Form.useForm<CreateMenuReq>();
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const permission = editor.kind === 'permission';
  const detail = useQuery({
    queryKey: [queryKeys.menus, 'detail', editor.id], queryFn: () => fetchMenu(editor.id!),
    enabled: editor.id !== null, refetchOnWindowFocus: false, staleTime: 0,
  });
  const [original, setOriginal] = useState<CreateMenuReq>();
  if (!original && detail.isSuccess && !detail.isFetching && detail.data.id === editor.id) setOriginal(editableValues(detail.data));
  const initialValues = useMemo(() => editor.id === null
    ? { ...defaults, parent_id: editor.parentId ?? 0, type: permission ? 3 : 2, visible: !permission }
    : original, [editor.id, editor.parentId, permission, original]);
  const resetDraft = useFormDraft(form, { entityKey: editor.id ?? 'new', values: initialValues });
  const save = useMutation({
    onMutate: captureQueryIdentity,
    mutationFn: (change: { create: CreateMenuReq } | { id: number; patch: UpdateMenuReq }) =>
      'create' in change ? createMenu(change.create) : updateMenu(change.id, change.patch),
    onSuccess: async (_result, _change, identity) => {
      if (!await invalidateMenuData(queryClient, identity)) return;
      message.success(permission ? '操作权限已保存' : editor.id === null ? '菜单已创建' : '菜单已更新');
      onClose();
    },
  });
  const conflict = save.error instanceof ApiError && save.error.code === 409 && editor.id !== null;
  const wrongType = !!detail.data && (permission ? detail.data.type !== 3 : detail.data.type !== 1 && detail.data.type !== 2);
  const blocked = !resourcesReady || wrongType || conflict || editor.id !== null && (!original || detail.isFetching || detail.isError);
  async function reloadMenu() {
    const latest = await detail.refetch();
    if (!latest.isSuccess || latest.data.id !== editor.id) return;
    const values = editableValues(latest.data);
    setOriginal(values);
    resetDraft(values);
    save.reset();
  }
  function onFinish(values: CreateMenuReq) {
    if (blocked || save.isPending) return;
    if (editor.id === null) {
      const data = { ...defaults, ...initialValues, ...values, sort: values.sort ?? 0 };
      if (permission) data.name ||= data.perm_code?.replace(/[^a-zA-Z0-9_-]/g, '_').slice(0, 64) ?? '';
      save.mutate({ create: data });
      return;
    }
    if (!original) return;
    const patch = buildMenuEditPatch(original, values);
    if (!patch.expected_values) { onClose(); return; }
    save.mutate({ id: editor.id, patch });
  }
  const title = permission ? editor.id === null ? '新增操作权限' : '编辑操作权限' : editor.id === null ? '新增菜单' : '编辑菜单';
  return <Modal title={title} open width={720}
    onCancel={() => { if (!save.isPending) onClose(); }} onOk={() => form.submit()}
    confirmLoading={save.isPending} okButtonProps={{ disabled: blocked }}
    cancelButtonProps={{ disabled: save.isPending }} closable={!save.isPending} mask={{ closable: !save.isPending }} destroyOnHidden>
    {editor.id !== null && <QueryState isPending={detail.isFetching} error={detail.error} onRetry={() => { void detail.refetch(); }} />}
    {wrongType && <Alert type="warning" showIcon title="资源类型已变化，请关闭后重新打开。" />}
    {conflict && <Alert type="warning" showIcon title="菜单或操作权限已被其他管理员修改"
      description="本次修改未保存。重新加载会丢弃当前草稿，请核对最新配置后再编辑。"
      action={<Button loading={detail.isFetching} onClick={() => void reloadMenu()}>重新加载菜单</Button>} />}
    {!resourcesReady && <Alert type="info" showIcon title="资源列表正在刷新或加载失败，暂时无法保存。" />}
    <Form name={permission ? 'permission-editor' : 'menu-editor'} form={form} layout="vertical"
      initialValues={initialValues} disabled={save.isPending || blocked}
      onFinish={onFinish}>
      {permission ? <PermissionFields resources={resources} lockParent={editor.id === null && editor.parentId !== undefined} />
        : <MenuFields resources={resources} editingId={editor.id} />}
    </Form>
  </Modal>;
}
