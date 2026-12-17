import type { CreateDictReq, CreateMenuReq, UpdateDictReq, UpdateMenuReq } from '../api/types';

// 只比较表单允许修改的字段，避免把详情中的 ID、时间或隐藏字段带回请求。
function editPatch<T extends object>(original: T, values: Partial<T>, fields: readonly (keyof T)[]) {
  const patch: Partial<T> = {};
  const expected: Partial<T> = {};
  for (const key of fields) {
    const value = values[key];
    if (value == null || value === original[key]) continue;
    patch[key] = value;
    expected[key] = original[key];
  }
  return Object.keys(patch).length ? { ...patch, expected_values: expected } : {};
}

export function buildMenuEditPatch(original: CreateMenuReq, values: Partial<CreateMenuReq>): UpdateMenuReq {
  const fields: (keyof CreateMenuReq)[] = ['parent_id', 'title', 'name', 'type', 'path', 'component', 'perm_code', 'icon', 'sort', 'visible', 'status'];
  if (values.api_ids) {
    const previous = new Set(original.api_ids);
    const selected = new Set(values.api_ids);
    if (previous.size !== selected.size || [...previous].some(id => !selected.has(id))) fields.push('api_ids');
  }
  return editPatch(original, values, fields);
}

export function buildDictEditPatch(original: CreateDictReq, values: Partial<CreateDictReq>): UpdateDictReq {
  const fields: (keyof CreateDictReq)[] = ['name', 'code', 'description', 'status'];
  const previous = original.items ?? [];
  if (values.items && (previous.length !== values.items.length || values.items.some((item, index) => {
    const old = previous[index];
    return old.label !== item.label || old.value !== item.value || old.sort !== item.sort;
  }))) fields.push('items');
  return editPatch(original, values, fields);
}
