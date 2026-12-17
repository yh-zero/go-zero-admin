import assert from 'node:assert/strict';
import test from 'node:test';
import { buildDictEditPatch, buildMenuEditPatch } from '../src/utils/resourceEditPatch.ts';

const menu = { title: '原名', parent_id: 2, type: 2, sort: 4, visible: true, status: 1, icon: 'menu', api_ids: [4, 6] };
const dictionary = { name: '类型', code: 'type', description: '说明', status: 1, items: [{ label: '普通', value: 'default', sort: 0 }] };

test('菜单仅修改标题时不提交结构字段和 API 关联，恢复原值时不发请求', () => {
  assert.deepEqual(buildMenuEditPatch(menu, { ...menu, title: '新名', api_ids: [6, 4] }),
    { title: '新名', expected_values: { title: '原名' } });
  assert.deepEqual(buildMenuEditPatch(menu, { ...menu, api_ids: [6, 4, 6] }), {});
  assert.deepEqual(buildMenuEditPatch(menu, { parent_id: null, sort: undefined }), {});
});

test('菜单清空、关闭可见、归根和 API 空集保留本次编辑对应的原值', () => {
  assert.deepEqual(buildMenuEditPatch(menu, { parent_id: 0, sort: 0, visible: false, icon: '', api_ids: [] }),
    { parent_id: 0, sort: 0, visible: false, icon: '', api_ids: [],
      expected_values: { parent_id: 2, sort: 4, visible: true, icon: 'menu', api_ids: [4, 6] } });
  assert.deepEqual(buildMenuEditPatch({ ...menu, api_ids: [] }, { api_ids: [2] }),
    { api_ids: [2], expected_values: { api_ids: [] } });
  assert.deepEqual(buildMenuEditPatch({ ...menu, type: 3, perm_code: 'sys:module:edit' }, { perm_code: 'sys:module:review' }),
    { perm_code: 'sys:module:review', expected_values: { perm_code: 'sys:module:edit' } });
});

test('字典描述单独清空时不回传字典项，字典项按顺序比较并区分省略和清空', () => {
  assert.deepEqual(buildDictEditPatch(dictionary, { ...dictionary, description: '', items: [{ ...dictionary.items[0] }] }),
    { description: '', expected_values: { description: '说明' } });
  assert.deepEqual(buildDictEditPatch(dictionary, { items: null }), {});
  assert.deepEqual(buildDictEditPatch(dictionary, { items: [] }), { items: [], expected_values: { items: dictionary.items } });
  const items = [...dictionary.items, { label: '其他', value: 'other', sort: 1 }];
  assert.deepEqual(buildDictEditPatch({ ...dictionary, items: [] }, { items }), { items, expected_values: { items: [] } });
  assert.deepEqual(buildDictEditPatch({ ...dictionary, items }, { items: items.toReversed() }),
    { items: items.toReversed(), expected_values: { items } });
});
