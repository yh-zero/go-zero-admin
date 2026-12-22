import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { checkContract, responseTags } from './check-contract.mjs';
import { checkPermissions, permissionSeeds } from './check-permissions.mjs';
import { routeKey, withClient } from './inspect-client.mjs';

const sql = readFileSync('../go-zero-admin/data/db/init/mysql-all.sql', 'utf8');
const raw = JSON.parse(readFileSync('../go-zero-admin/data/api/generated/admin.json', 'utf8'));

test('直接运行检查脚本时参数错误须返回失败', () => {
  for (const [script, expected] of [['check-contract', /绝对路径/], ['check-permissions', /额外参数/]]) {
    const result = spawnSync(process.execPath, [`scripts/${script}.mjs`, 'invalid'], { encoding: 'utf8' });
    assert.equal(result.status, 1);
    assert.match(result.stderr, expected);
  }
});

test('统一路由格式保留请求方法、静态路径和参数顺序', () => {
  assert.equal(routeKey('GET', '/v1/sys/dict/:id/'), routeKey('get', '/v1/sys/dict/{id}'));
  assert.notEqual(routeKey('GET', '/sys/user/:id'), routeKey('PUT', '/sys/user/:id'));
  assert.notEqual(routeKey('GET', '/sys/:id/a'), routeKey('GET', '/sys/a/:id'));
});

test('核对实际调用点的参数、结果和协议，保留可选字段与方向差异', () => {
  const tags = responseTags();
  withClient(client => {
    function fixture(method, path) {
      const calls = client.calls.filter(call => call.key === routeKey(method, path));
      assert.ok(calls.length, path);
      const op = structuredClone(raw.paths[path][method]);
      const result = op.responses['200'].schema;
      const properties = { code: { type: 'integer' }, msg: { type: 'string' }, result };
      op.responses['200'].schema = { type: 'object', properties };
      const doc = { swagger: '2.0', paths: { [path]: { [method]: op } } };
      const check = () => checkContract(doc, { ...client, calls }, tags);
      return { op, result, check, doc, calls };
    }

    const list = fixture('get', '/v1/sys/dict/list');
    list.op.parameters = list.op.parameters.filter(p => p.in === 'query');
    list.result.properties.extra = { type: 'string' };
    assert.deepEqual(list.check().errors, []);
    assert.match(list.check().pending.join('\n'), /必填性/);
    delete list.result.properties.extra;
    assert.deepEqual(list.check().pending, []);
    const dict = list.result.properties.list.items;
    const required = dict.required;
    delete dict.required;
    assert.match(list.check().errors.join('\n'), /result\.list\[\]\.name 契约可省略/);
    dict.required = required;
    list.result.properties.list.items.properties.items.items.properties.sort.type = 'string';
    assert.match(list.check().errors.join('\n'), /result\.list\[\]\.items\[\]\.sort 类型不符/);
    list.result.required = ['list'];
    assert.match(list.check().errors.join('\n'), /result\.total 契约可省略/);
    list.op.parameters[0].required = true;
    assert.match(list.check().errors.join('\n'), /query\.page 缺少必填/);
    list.op.parameters[0].default = 1;
    assert.doesNotMatch(list.check().errors.join('\n'), /query\.page/);
    list.doc.paths['/v1/sys/dict/list'] = { post: list.op };
    assert.match(list.check().errors.join('\n'), /未注册该方法/);

    const edit = fixture('put', '/v1/sys/dict/{id}');
    assert.deepEqual(edit.check().errors, []);
    const body = edit.op.parameters.find(p => p.in === 'body').schema;
    body.required = ['name'];
    delete body.properties.expected_values.properties.status;
    assert.match(edit.check().errors.join('\n'), /body\.name 缺少必填/);
    assert.match(edit.check().errors.join('\n'), /body\.expected_values\.status 契约中没有/);

    const ai = fixture('delete', '/v1/sys/ai/apps/{id}');
    const version = ai.op.parameters.find(p => p.name === 'version');
    assert.match(ai.check().errors.join('\n'), /query\.version/);
    version.in = 'query';
    assert.deepEqual(ai.check().errors, []);
    const mixed = fixture('get', '/v1/sys/dict/list');
    mixed.calls[0] = { ...mixed.calls[0], queryArgs: ai.calls[0].queryArgs };
    mixed.op.parameters = [...mixed.op.parameters.filter(p => p.in === 'query'), { ...version }];
    assert.deepEqual(mixed.check().errors, []);
    mixed.op.parameters.at(-1).type = 'string';
    assert.match(mixed.check().errors.join('\n'), /query\.version 类型不符/);
    ai.op.parameters.find(p => p.name === 'id').type = 'string';
    assert.match(ai.check().errors.join('\n'), /path\.id 类型不符/);
    const tenant = fixture('delete', '/v1/sys/tenant/{id}');
    assert.deepEqual(tenant.check().errors, []);
    const download = fixture('get', '/v1/sys/export/tasks/{id}/download');
    assert.match(download.check().errors.join('\n'), /传输协议/);
    download.op.produces = ['text/csv', 'application/json'];
    assert.match(download.check().errors.join('\n'), /特殊响应缺少/);
    download.op.responses['200'].schema = { type: 'file' };
    assert.deepEqual(download.check().errors, []);
    const upload = fixture('post', '/v1/sys/file/upload-multipart');
    upload.op.consumes = ['multipart/form-data'];
    assert.match(upload.check().errors.join('\n'), /formData\.file/);
    upload.op.parameters.push({ name: 'file', in: 'formData', type: 'file', required: true });
    assert.deepEqual(upload.check().errors, []);
  });
});

test('复核菜单授权关联、界面使用的操作码和预检，识别错绑、漏绑与越界预检', () => {
  const seeds = permissionSeeds(sql);
  withClient(client => {
    const original = checkPermissions(client, seeds);
    assert.deepEqual(original.errors, []);
    const request = client.calls.find(c => c.key === 'PUT /v1/sys/dict/{}');
    const one = { ...client, calls: [request] };
    const mismatch = checkPermissions(one, seeds, () => 'sys:dict:add');
    assert.match(mismatch.errors.join('\n'), /未关联 sys:dict:add/);
    const menu_id = seeds.sys_menu.find(m => m.perm_code === 'sys:dict:add').id;
    const api_id = seeds.sys_api.find(a => a.method === 'PUT' && a.path === '/v1/sys/dict/:id').id;
    const extra = { ...seeds, sys_permission: [...seeds.sys_permission, { menu_id, api_id }] };
    assert.match(checkPermissions(one, extra).pending.join('\n'), /额外关联.*sys:dict:add/);
    const missing = checkPermissions(one, seeds, () => undefined);
    assert.match(missing.errors.join('\n'), /缺少受限操作/);
    const read = client.calls.find(c => c.key === 'GET /v1/sys/ai/connections');
    const skipped = checkPermissions({ ...one, calls: [read] }, seeds, () => undefined);
    assert.match(skipped.errors.join('\n'), /缺少受限操作/);
    const hidden = checkPermissions({ ...one, buttons: one.buttons.filter(b => b.code !== 'sys:dict:edit') }, seeds);
    assert.match(hidden.errors.join('\n'), /找不到前端操作权限码 sys:dict:edit/);
    const own = client.calls.find(c => c.key === 'POST /v1/sys/notification/my/read');
    const blocked = checkPermissions({ ...client, calls: [own] }, seeds, () => 'sys:notification:manage');
    assert.match(blocked.errors.join('\n'), /额外的前端权限码/);
    seeds.sys_permission.push({ menu_id: '99999999', api_id: '99999999' });
    assert.match(checkPermissions(one, seeds).errors.join('\n'), /不存在的菜单或接口/);
  }, { buttons: true });
});

test('无法解析的初始化 SQL 不允许静默通过', () => {
  assert.throws(() => permissionSeeds(''), /找不到初始化种子/);
  assert.throws(() => permissionSeeds(sql + '\nINSERT INTO sys_menu (id) VALUES (NOW());'), /无法核对 sys_menu/);
  assert.throws(() => permissionSeeds(sql + '\nINSERT INTO sys_api SELECT * FROM tmp;'), /无法核对 sys_api/);
});
