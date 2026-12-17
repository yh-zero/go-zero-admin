import type { AiApp, AiField, AiKind } from '../../api/types';

export function configurableFields(kind: AiKind, fields: AiField[] = []) {
  return fields.filter(field => kind !== 'workflow' || field.name !== 'query');
}

export function fieldError(field: AiField, raw = '', fixed = false) {
  const value = raw.trim();
  if (!value) return !fixed && field.required ? '请填写' + (field.label || field.name) : undefined;
  const limit = Math.min(field.max_length || 16000, 16000);
  if (Array.from(raw).length > limit) return '最多输入 ' + limit + ' 字';
  if (raw.includes('\0')) return '输入包含无效字符';
  if (field.type === 'number' && (!/^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:e[+-]?\d+)?$/i.test(raw) || !Number.isFinite(Number(raw)))) return '请输入有效数字';
  if (field.type === 'select' && !field.options.includes(raw)) return '请选择有效选项';
}

export function fieldValues(fields: AiField[], values: string[] = []) {
  return Object.fromEntries(fields.flatMap((field, i) => values[i]?.trim() ? [[field.name, values[i]]] : []));
}

export function exceedsInputLimit(values: Record<string, string>) {
  return Object.keys(values).length > 32 || Object.values(values).reduce((n, v) => n + Array.from(v).length, 0) > 16000;
}

export function messageInputs(app: AiApp, draft: string, values: string[]) {
  const inputs = fieldValues(app.fields ?? [], values);
  let question = draft.trim();
  if (app.kind === 'workflow' && app.synced) {
    // fieldValues 已排除纯空白值，保留上游选项的精确内容。
    question = app.fields.some(field => field.name === 'query') ? inputs.query ?? '' : '运行工作流 ' + app.name;
    delete inputs.query;
  }
  return { question, inputs: Object.keys(inputs).length ? inputs : undefined };
}
