import { Form, Input, Select } from 'antd';
import type { AiField } from '../../api/types';
import { fieldError } from './inputValues';
import styles from './ai.module.css';

interface Props {
  fields: AiField[];
  constants?: Record<string, string>;
  workflow?: boolean;
}

export function AiFields({ fields, constants, workflow }: Props) {
  if (!fields.length) return null;
  const fixed = constants !== undefined;
  const query = workflow && fields.find(field => field.name === 'query');
  return <>
    <p className={styles.hint}>
      {fixed && '固定值由所有授权用户共用，请勿填写密钥。留空由用户填写。'}
      {query ? '「' + (query.label || 'query') + '」为工作流提问，必填且单独计数。其他参数' : '应用参数'}与固定值合计最多 16000 字。
    </p>
    <div className={styles.fields}>{fields.map((field, index) => {
      const label = field.label || field.name;
      const spec = field === query ? { ...field, required: true } : field;
      const placeholder = fixed ? '由用户填写' : '请输入' + label;
      // 以序号注册表单项，不将外部平台字段名用作嵌套路径。
      return <Form.Item key={field.name} name={['values', index]} preserve={false}
        required={!fixed && spec.required} label={label}
        initialValue={fixed ? Object.hasOwn(constants, field.name) ? constants[field.name] : undefined : field.default || undefined}
        rules={[{ validator: (_, value) => {
          const error = fieldError(spec, value, fixed);
          return error ? Promise.reject(new Error(error)) : Promise.resolve();
        } }]}>
        {field.type === 'select' ? <Select allowClear placeholder={fixed ? placeholder : '请选择' + label}
          options={field.options.map(value => ({ value, label: value }))} />
          : field.type === 'paragraph' ? <Input.TextArea autoSize={{ minRows: 2, maxRows: 4 }} placeholder={placeholder} />
            : <Input allowClear placeholder={placeholder} inputMode={field.type === 'number' ? 'decimal' : 'text'} />}
      </Form.Item>;
    })}</div>
  </>;
}
