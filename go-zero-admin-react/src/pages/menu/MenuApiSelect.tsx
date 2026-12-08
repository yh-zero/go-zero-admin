import { Form, Select } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { fetchApiOptions } from '../../api/resource';
import { queryKeys } from '../../utils/queryKeys';

export function MenuApiSelect() {
  const query = useQuery({ queryKey: [queryKeys.apiResources, 'options'], queryFn: fetchApiOptions });
  const options = (query.data ?? []).map(item => ({ value: item.id, label: `${item.method} ${item.path}${item.title ? `（${item.title}）` : ''}` }));
  return <Form.Item name="api_ids" label="关联 API" extra={query.isError ? '接口列表读取失败，暂时无法调整关联。' : '为获得此菜单的角色授予所选接口权限。'}>
    <Select mode="multiple" allowClear showSearch optionFilterProp="label" options={options} disabled={query.isSuccess ? undefined : true}
      loading={query.isPending} placeholder="选择需要授权的接口" />
  </Form.Item>;
}
