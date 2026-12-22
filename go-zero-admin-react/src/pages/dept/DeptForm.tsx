import { App, Form, Input, InputNumber, Modal, Select, TreeSelect } from 'antd';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { createDept, updateDept } from '../../api/dept';
import { ActiveUserSelect, type ActiveUserChoice } from '../../components/ActiveUserSelect';
import type { CreateDeptReq, DeptInfo, UpdateDeptReq } from '../../api/types';
import { QueryState } from '../../components/QueryState';
import { useFormDraft } from '../../hooks/useFormDraft';
import { buildTree } from '../../utils/tree';
import { statusOptions } from '../../utils/formOptions';
import { captureQueryIdentity, invalidateDeptData } from '../../utils/queryInvalidation';
import { queryKeys } from '../../utils/queryKeys';

interface DeptFormProps {
  open: boolean;
  dept?: DeptInfo;
  initialParentId?: number;
  canReadUsers: boolean;
  departments: DeptInfo[];
  departmentsPending: boolean;
  departmentsError: Error | null;
  onRetryDepartments: () => void;
  onCancel: () => void;
  onSaved: () => void;
}
type DeptFormValues = Omit<CreateDeptReq, 'leader' | 'leader_user_id'> & { leader_selection?: ActiveUserChoice };

function allowedParents(departments: DeptInfo[], currentId?: number) {
  const excluded = new Set<number>(currentId === undefined ? [] : [currentId]);
  const queue = currentId === undefined ? [] : [currentId];
  while (queue.length) {
    const parent = queue.shift();
    for (const item of departments) {
      if (item.parent_id === parent && !excluded.has(item.id)) { excluded.add(item.id); queue.push(item.id); }
    }
  }
  return departments.filter(item => !excluded.has(item.id));
}

export default function DeptForm({ open, dept, initialParentId = 0, canReadUsers, departments, departmentsPending,
  departmentsError, onRetryDepartments, onCancel, onSaved }: DeptFormProps) {
  const [form] = Form.useForm<DeptFormValues>();
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const blocked = departmentsPending || Boolean(departmentsError);
  const save = useMutation({
    mutationKey: [queryKeys.depts],
    onMutate: captureQueryIdentity,
    mutationFn: (values: DeptFormValues) => {
      const { leader_selection, ...fields } = values;
      if (!dept) return createDept({ ...fields, leader_user_id: leader_selection?.value ?? 0 });
      const changes: UpdateDeptReq = Object.fromEntries(Object.entries(fields)
        .filter(([key]) => form.isFieldTouched(key as keyof DeptFormValues)));
      if (form.isFieldTouched('leader_selection')) changes.leader_user_id = leader_selection?.value ?? 0;
      return updateDept(dept.id, changes);
    },
    onSuccess: async (_result, _values, identity) => {
      if (!await invalidateDeptData(queryClient, identity, { type: dept ? 'update' : 'create' })) return;
      message.success(dept ? '部门已更新' : '部门已创建');
      onSaved();
    },
  });
  const initialValues: Partial<DeptFormValues> = dept ? { ...dept,
    leader_selection: dept.leader_user_id ? { value: dept.leader_user_id, label: dept.leader || `用户 #${dept.leader_user_id}` }
      : dept.leader ? { value: 0, label: `原负责人：${dept.leader}` } : undefined,
  } : { parent_id: initialParentId, sort: 0, status: 1 };
  useFormDraft(form, { open, entityKey: dept?.id ?? `new:${initialParentId}`, values: initialValues });

  return <Modal title={dept ? '编辑部门' : initialParentId ? '新增子部门' : '新增部门'} width={680} open={open}
    onCancel={() => { if (!save.isPending) onCancel(); }} onOk={() => form.submit()} confirmLoading={save.isPending}
    okButtonProps={{ disabled: blocked }} cancelButtonProps={{ disabled: save.isPending }}
    closable={!save.isPending} mask={{ closable: !save.isPending }} keyboard={!save.isPending} destroyOnHidden>
    <QueryState isPending={departmentsPending} error={departmentsError} onRetry={onRetryDepartments} />
    <Form name="dept-editor" className="editor-grid" form={form} layout="vertical"
      disabled={save.isPending || blocked} onFinish={values => {
        // 表单校验可能在按钮禁用前连续完成，按实际在途写入去重。
        if (!blocked && !queryClient.isMutating({ mutationKey: [queryKeys.depts] })) save.mutate(values);
      }}>
      <Form.Item name="parent_id" label="上级部门" rules={[{ required: true }]}
        extra={dept ? '移动后子部门随之调整，不能移到自身或下级部门。' : undefined}>
        <TreeSelect treeData={[{ id: 0, name: '顶级部门', children: buildTree(allowedParents(departments, dept?.id)) }]}
          fieldNames={{ label: 'name', value: 'id', children: 'children' }} treeDefaultExpandAll showSearch treeNodeFilterProp="name" />
      </Form.Item>
      <Form.Item name="name" label="部门名称" rules={[{ required: true, whitespace: true, message: '请输入部门名称' }]}><Input maxLength={64} /></Form.Item>
      <Form.Item name="leader_selection" label="负责人" extra={!canReadUsers ? '无用户查询权限，负责人保持不变。'
        : dept?.leader && !dept.leader_user_id ? `原负责人：${dept.leader}；选择用户后关联账号，不自动授权。` : '仅关联负责人账号，不自动授予管理权限。'}>
        <ActiveUserSelect enabled={open && canReadUsers} cacheKey="dept-leader-options" placeholder="输入用户名搜索并选择负责人" />
      </Form.Item>
      <Form.Item name="phone" label="联系电话"><Input maxLength={20} /></Form.Item>
      <Form.Item name="email" label="邮箱" rules={[{ type: 'email', message: '请输入有效邮箱' }]}><Input maxLength={128} /></Form.Item>
      <Form.Item name="sort" label="排序"><InputNumber min={0} precision={0} /></Form.Item>
      <Form.Item name="status" label="状态" rules={[{ required: true }]} extra="存在子部门、成员或部门授权时，需先处理关联数据才能停用。">
        <Select options={statusOptions} />
      </Form.Item>
    </Form>
  </Modal>;
}
