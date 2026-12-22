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

function inputLength(values: Record<string, string>) {
  return Object.values(values).reduce((n, v) => n + Array.from(v).length, 0);
}

export function exceedsInputLimit(values: Record<string, string>, remaining = 16000) {
  return Object.keys(values).length > 32 || inputLength(values) > remaining;
}

// 可选项留空会使用上游默认值，需为最短有效输入预留空间。工作流 query 校验可用性但单独计数。
export function fixedInputError(fields: AiField[], fixed: Record<string, string>, kind: AiKind) {
  if (exceedsInputLimit(fixed)) return '固定值最多 32 项，合计不能超过 16000 字';
  let minimum = 0;
  for (const field of fields) {
    const query = kind === 'workflow' && field.name === 'query';
    if (Object.hasOwn(fixed, field.name) || (!query && !field.required && !field.default)) continue;
    if (field.type !== 'select') { if (!query) minimum++; continue; }
    let shortest = Infinity;
    for (const option of field.options) {
      const size = Array.from(option).length;
      if (option.trim() && !option.includes('\0') && size <= (field.max_length || 16000) && size <= 16000) {
        shortest = Math.min(shortest, size);
      }
    }
    if (!Number.isFinite(shortest)) return '参数“' + (field.label || field.name) + '”没有有效选项，请检查上游表单';
    if (!query) minimum += shortest;
  }
  if (inputLength(fixed) + minimum > 16000) return '请缩短固定值，为其余必填或带默认值的参数至少预留 ' + minimum + ' 字';
}

export function inputBudgetError(app: AiApp, inputs: Record<string, string> = {}) {
  // 旧服务不返回剩余额度。显式的 0 表示固定值已用完额度。
  const remaining = app.input_remaining ?? 16000;
  const fields = configurableFields(app.kind, app.fields);
  // 未填写的可选项会由服务端补齐上游默认值。
  const defaults = fields.reduce((n, field) => n + (Object.hasOwn(inputs, field.name) ? 0 : Array.from(field.default || '').length), 0);
  if (exceedsInputLimit(inputs, remaining - defaults)) {
    return '参数最多 32 项，含默认值合计不能超过 ' + remaining + ' 字';
  }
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
