import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';

// 仅由随机项目名的隔离演示栈调用。所有用户操作都经过正式 HTTP 鉴权和数据范围校验。
export async function checkUserModule(origin, adminToken, page, checkDevice) {
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
  assert(adminToken, '管理员登录未返回凭据');
  const prefix = 'demo' + randomUUID().replaceAll('-', '').slice(0, 12);
  const reader = prefix + 'reader';
  const member = prefix + 'member';
  const password = 'Aa9!' + randomUUID();

  async function request(token, method, path, body, expected = 200, dept) {
    const headers = { 'content-type': 'application/json' };
    if (token) headers.authorization = 'Bearer ' + token;
    if (dept) headers['x-dept-id'] = String(dept);
    const response = await fetch(origin + '/v1/sys' + path, {
      method, headers, body: JSON.stringify(body), signal: AbortSignal.timeout(15_000),
    });
    assert.equal(response.status, 200, method + ' ' + path);
    if ((path.endsWith('/download') || path === '/device/export') && expected === 200) {
      assert.match(response.headers.get('content-type') || '', /^text\/csv/);
      return response.text();
    }
    const { code, result } = await response.json();
    assert.equal(code, expected, method + ' ' + path + ' 业务码 ' + code);
    return result;
  }
  const admin = request.bind(null, adminToken);
  // 演示角色 4 只能查看当前部门。部门 3 是部门 2 的下级，同样不在范围内。
  const newReader = { username: reader, password, dept_id: 2, role_ids: [4] };
  await admin('POST', '/user/create', newReader);
  await admin('POST', '/user/create', newReader, 10006);
  await admin('POST', '/user/create', { username: member, password, dept_id: 3, real_name: '示例人员' });
  const list = '/user/list?page=1&page_size=10&username=' + prefix;
  const { list: users, total } = await admin('GET', list);
  assert.equal(total, 2);
  const readerId = users.find(user => user.username === reader)?.id;
  const memberId = users.find(user => user.username === member)?.id;
  assert(readerId > 0 && memberId > 0 && readerId !== memberId);
  const detail = '/user/' + memberId;
  const before = (await admin('GET', detail)).user;
  assert.equal(before.dept_id, 3);
  await admin('PUT', detail, { nickname: '已更新' });
  const after = (await admin('GET', detail)).user;
  assert.equal(after.nickname, '已更新');
  assert.equal(after.real_name, '示例人员');

  const login = await request(null, 'POST', '/auth/login', { username: reader, password });
  assert(login.access_token, '部门账号登录未返回凭据');
  const restricted = request.bind(null, login.access_token);
  if (checkDevice) await checkDevice({ page, origin, admin, restricted, prefix });
  // 对照管理入口和本人菜单，权限收窄不能影响本人导航。
  for (const path of ['/api/list', '/menu/list']) {
    assert((await admin('GET', path)).total > 0, path + ' 管理员列表为空');
    await restricted('GET', path, undefined, 403, 2);
  }
  await restricted('GET', '/menu/my', undefined, 200, 2);
  await restricted('GET', '/menu/tree', undefined, 403, 2);
  await restricted('POST', '/menu/create', { name: prefix, title: '越权', type: 1 }, 403, 2);
  await restricted('DELETE', '/api/1', undefined, 403, 2);
  await restricted('DELETE', '/menu/1', undefined, 403, 2);
  const scoped = await restricted('GET', list, undefined, 200, 2);
  assert.equal(scoped.total, 1);
  assert.equal(scoped.list[0].id, readerId);
  assert.equal((await restricted('GET', '/user/' + readerId)).user.dept_id, 2);
  await restricted('GET', detail, undefined, 403);
  await restricted('GET', list, undefined, 403, 3);
  await restricted('PUT', detail, { nickname: '越权写入' }, 403);
  await restricted('DELETE', detail, undefined, 403);
  assert.equal((await admin('GET', detail)).user.nickname, '已更新');

  const params = { type: 'users', params: JSON.stringify({ username: prefix, dept_id: 3 }) };
  await restricted('POST', '/export/tasks', params, 403);
  const { task } = await admin('POST', '/export/tasks', params);
  assert(task.id > 0);
  const taskPath = '/export/tasks/' + task.id;
  const deadline = Date.now() + 30_000;
  let current = task;
  while (['pending', 'running'].includes(current.status) && Date.now() < deadline) {
    await delay(250);
    current = (await admin('GET', taskPath)).task;
  }
  assert.equal(current.status, 'succeeded');
  assert.equal(current.total_rows, 1);
  const csv = await admin('GET', taskPath + '/download');
  assert(csv.startsWith('id,username,dept_id,') && csv.includes(`\n${memberId},${member},3,示例人员,已更新,`));
  assert(!csv.includes(reader), '导出包含筛选范围外的数据');
  await restricted('GET', taskPath + '/download', undefined, 403);

  await admin('DELETE', detail);
  await admin('GET', detail, undefined, 10001);
  await admin('DELETE', '/user/' + readerId);
  assert.equal((await admin('GET', list)).total, 0);
  console.log('用户模块示例通过，已验证增删改查、部分更新、部门隔离、越权拒绝及异步导出');
  await checkResourceEdits(admin, prefix);
}

// 两个编辑者各自持有同一份原值，分别覆盖无交叉编辑与过期编辑。
async function checkResourceEdits(admin, prefix) {
  const code = prefix + 'status';
  const nextCode = code + 'v2';
  const name = '设备状态';
  const items = [{ label: '运行中', value: 'active', sort: 1 }];
  await admin('POST', '/dict/create', { name, code, items: [] });
  const initial = (await admin('GET', '/dict/code/' + code)).dict;
  assert(initial.id > 0 && initial.name === name);
  const dict = '/dict/' + initial.id;
  await admin('PUT', dict, { name: '设备运行状态', code: nextCode, expected_values: { name, code } });
  await admin('GET', '/dict/code/' + code, undefined, 20005);
  await admin('PUT', dict, { items, expected_values: { items: [] } });
  await admin('PUT', dict, {
    name: '过期提交', description: '应当回滚', expected_values: { name, description: '' },
  }, 409);
  const current = (await admin('GET', '/dict/code/' + nextCode)).dict;
  assert.equal(current.id, initial.id);
  assert.equal(current.description, '');
  assert.equal(current.name, '设备运行状态');
  assert.deepEqual(current.items, items);
  await admin('PUT', dict, { items: [], expected_values: { items } });
  assert.equal((await admin('GET', '/dict/code/' + nextCode)).dict.items.length, 0);
  await admin('DELETE', dict);
  await admin('GET', '/dict/code/' + nextCode, undefined, 20005);

  const title = '设备示例';
  await admin('POST', '/menu/create', { name: prefix, title, type: 1, visible: false });
  const created = (await admin('GET', '/menu/tree')).list.find(menu => menu.name === prefix);
  assert(created?.id > 0 && created.title === title);
  const menu = '/menu/' + created.id;
  await admin('PUT', menu, { title: '设备目录', expected_values: { title } });
  await admin('PUT', menu, { title: '过期标题', visible: true, expected_values: { title, visible: false } }, 409);
  const result = (await admin('GET', menu)).menu;
  assert.equal(result.title, '设备目录');
  assert.equal(result.visible, false);
  await admin('DELETE', menu);
  await admin('GET', menu, undefined, 20003);
  console.log('字典和菜单编辑通过，已验证改名、非冲突字段、空数组、过期提交回滚与删除');
}
