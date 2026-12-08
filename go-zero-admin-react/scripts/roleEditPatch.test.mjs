import assert from 'node:assert/strict';
import test from 'node:test';
import { buildRoleEditPatch } from '../src/pages/role/roleEditPatch.ts';

const original = {
  name: '运营', code: 'operations', description: '旧说明', sort: 1, status: 1,
  data_scope: 'SELF', read_data_scope: 'ALL', write_data_scope: 'DEPT', export_data_scope: 'INHERIT',
};

test('角色编辑只发送实际变化的字段，普通资料不附带范围', () => {
  assert.deepEqual(buildRoleEditPatch(original, original), {});
  assert.deepEqual(buildRoleEditPatch(original, { ...original, description: '', status: 2, sort: 0 }),
    { description: '', status: 2, sort: 0 });
});

test('基础、查询、写入与导出分别使用打开详情时的旧值', () => {
  for (const field of ['data_scope', 'read_data_scope', 'write_data_scope', 'export_data_scope']) {
    assert.deepEqual(buildRoleEditPatch(original, { ...original, [field]: 'DEPT_AND_CHILDREN' }),
      { [field]: 'DEPT_AND_CHILDREN', expected_scope_values: { [field]: original[field] } });
  }
  assert.deepEqual(buildRoleEditPatch(original, { ...original, name: '地区运营', read_data_scope: 'SELF', write_data_scope: 'INHERIT' }),
    { name: '地区运营', read_data_scope: 'SELF', write_data_scope: 'INHERIT',
      expected_scope_values: { read_data_scope: 'ALL', write_data_scope: 'DEPT' } });
});
