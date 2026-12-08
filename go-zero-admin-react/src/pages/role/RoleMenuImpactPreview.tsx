import { Alert, Flex, Tag, Typography } from 'antd';
import type { MenuInfo, RoleMenuImpact } from '../../api/types';

interface Props {
  impact: RoleMenuImpact;
  menus: MenuInfo[];
  previous: number[];
  selected: Set<number>;
  roleCode: string;
  enabled: boolean;
}

export function RoleMenuImpactPreview({ impact, menus, previous, selected, roleCode, enabled }: Props) {
  const initial = new Set(previous);
  const added = menus.filter(menu => selected.has(menu.id) && !initial.has(menu.id));
  const removed = menus.filter(menu => initial.has(menu.id) && !selected.has(menu.id));
  const shared = impact.has_global_binding || impact.hidden_department_count > 0 || impact.departments.length > 1;
  return <Alert type={shared ? 'warning' : 'info'} showIcon title={shared ? '角色绑定涉及其他部门' : '授权变更影响'}
    description={<Flex vertical gap={6}>
      <Flex wrap align="center" gap={6}>
        <Typography.Text strong>绑定用户 {impact.bound_user_count} 人</Typography.Text>
        {impact.departments.map(dept => <Tag key={dept.id}>{dept.name} · {dept.user_count} 人</Tag>)}
        {impact.hidden_department_count > 0 && <Tag>其他 {impact.hidden_department_count} 个部门</Tag>}
        {impact.has_global_binding && <Tag>全局绑定</Tag>}
        {impact.has_unassigned_binding && <Tag>未分配部门</Tag>}
      </Flex>
      {[{ label: '新增授权', resources: added }, { label: '撤销授权', resources: removed }].map(({ label, resources }) =>
        <Flex key={label} role="group" aria-label={label} wrap align="center" gap={4}>
          <Typography.Text>{label}（{resources.length}）</Typography.Text>
          {resources.map(menu => <Tag key={menu.id} title={menu.perm_code || menu.path || String(menu.id)}>
            {menu.title}{menu.perm_code && ` · ${menu.perm_code}`}
          </Tag>)}
        </Flex>)}
      {!enabled && <Typography.Text>角色已停用，重新启用后授权才会生效。</Typography.Text>}
      {roleCode === 'super_admin' && <Typography.Text>内置超级管理员拥有全局接口权限。这里的选择影响页面和按钮。</Typography.Text>}
    </Flex>} />;
}
