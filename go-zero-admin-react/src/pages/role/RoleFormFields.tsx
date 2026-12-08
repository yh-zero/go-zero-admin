import { Form, Input, InputNumber, Select } from 'antd';
import { actionScopeFields, actionScopeOptions, dataScopeOptions } from './roleOptions';
import { statusOptions } from '../../utils/formOptions';

interface Props { editing: boolean }

export function RoleFormFields({ editing }: Props) {
  return <>
    <Form.Item name="name" label="角色名称" rules={[{ required: true, whitespace: true }, { max: 64 }]}><Input /></Form.Item>
    <Form.Item name="code" label="角色编码" extra={editing ? '角色编码作为权限标识，创建后保持不变。' : '系统保留 * 以及 user:、role:、dept: 前缀，大小写均保留。'}
      rules={editing ? [] : [{ required: true, whitespace: true }, { pattern: /^(?!(?:user|role|dept):)[a-z][a-z0-9_:-]*$/i,
        message: '请使用非保留前缀，以字母开头，仅使用字母、数字、下划线、冒号或短横线' }, { max: 64 }]}>
      <Input disabled={editing} />
    </Form.Item>
    <Form.Item name="description" label="说明" className="field-full" rules={[{ max: 512 }]}><Input.TextArea rows={3} /></Form.Item>
    <Form.Item name="data_scope" label="基础数据范围" rules={[{ required: true }]}><Select options={dataScopeOptions} /></Form.Item>
    {actionScopeFields.map(field => <Form.Item key={field.name} name={field.name} label={field.label}>
      <Select options={actionScopeOptions} />
    </Form.Item>)}
    <Form.Item name="sort" label="排序" rules={[{ required: true }]}><InputNumber precision={0} min={0} max={2147483647} /></Form.Item>
    <Form.Item name="status" label="状态" rules={[{ required: true }]}><Select options={statusOptions} /></Form.Item>
  </>;
}
