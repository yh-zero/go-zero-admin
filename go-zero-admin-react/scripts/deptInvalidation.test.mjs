import assert from 'node:assert/strict';
import test from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { QueryObserver } from '@tanstack/react-query';
import { createServer } from 'vite';
import { queryKeys } from '../src/utils/queryKeys.ts';

test('部门写入后刷新受影响的缓存', async t => {
  const originalWindow = globalThis.window;
  const storage = { getItem: () => null, setItem() {}, removeItem() {} };
  globalThis.window = { localStorage: storage, sessionStorage: storage, addEventListener() {} };
  t.after(() => { globalThis.window = originalWindow; });
  const server = await createServer({ configFile: false, envFile: false, logLevel: 'error',
    optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, watch: null, ws: false } });
  t.after(() => server.close());
  const { useAuthStore } = await server.ssrLoadModule('/src/stores/auth.ts');
  const { queryClient: client } = await server.ssrLoadModule('/src/utils/queryClient.ts');
  const { switchDepartment } = await server.ssrLoadModule('/src/utils/request.ts');
  const { captureQueryIdentity, invalidateDeptData } = await server.ssrLoadModule('/src/utils/queryInvalidation.ts');
  const tree = [queryKeys.depts, {}];
  const members = [queryKeys.users, 'dept-members', { dept_id: 3, page: 1 }];
  const detail = [queryKeys.user, 7];
  t.afterEach(() => client.clear());

  await t.test('编辑时取消首次读取，旧响应迟到也不能覆盖刷新结果', async t => {
    const old = Promise.withResolvers();
    let calls = 0;
    const observer = new QueryObserver(client, { queryKey: tree,
      queryFn: () => ++calls === 1 ? old.promise : Promise.resolve('新部门') });
    t.after(observer.subscribe(() => {}));
    const pending = invalidateDeptData(client, captureQueryIdentity(), { type: 'update' });
    await setImmediate();
    old.resolve('旧部门');
    assert.equal(await pending, true);
    await setImmediate();
    assert.equal(calls, 2);
    assert.equal(client.getQueryData(tree), '新部门');
  });

  await t.test('只重读活跃查询，未打开的页面留待下次访问，菜单和权限不变', async t => {
    const inactive = [[queryKeys.myDepts], [queryKeys.profile], [queryKeys.directory, 1, { page: 2 }], members, detail];
    const menus = [queryKeys.myMenus];
    for (const key of [...inactive, menus, tree]) client.setQueryData(key, '缓存');
    const codes = ['sys:dept:edit'];
    useAuthStore.getState().setPermCodes(codes);
    let calls = 0;
    const observer = new QueryObserver(client, { queryKey: tree, queryFn: async () => ++calls });
    t.after(observer.subscribe(() => {}));
    assert.equal(await invalidateDeptData(client, captureQueryIdentity(), { type: 'update' }), true);
    assert.equal(calls, 1);
    for (const key of inactive) assert.equal(client.getQueryState(key).isInvalidated, true);
    assert.equal(client.getQueryState(menus).isInvalidated, false);
    assert.equal(useAuthStore.getState().permCodes, codes);
  });

  await t.test('新增后不重查即将关闭的负责人选择器，其他活跃成员列表照常刷新', async t => {
    const leaders = [queryKeys.users, 'dept-leader-options', { page: 1 }];
    const reads = [];
    for (const key of [leaders, members]) {
      client.setQueryData(key, []);
      t.after(new QueryObserver(client, { queryKey: key, queryFn: async () => reads.push(key) }).subscribe(() => {}));
    }
    client.setQueryData(detail, '原用户');
    assert.equal(await invalidateDeptData(client, captureQueryIdentity(), { type: 'create' }), true);
    assert.deepEqual(reads, [members]);
    assert.equal(client.getQueryState(leaders).isInvalidated, true);
    assert.equal(client.getQueryState(detail).isInvalidated, false);
  });

  await t.test('删除不再读取已删除部门的成员，刷新失败仍能重新读取部门树', async t => {
    let reads = 0, failed = true;
    client.setQueryData(members, []);
    client.setQueryData(tree, [3]);
    const options = { queryKey: members, queryFn: async () => ++reads };
    const table = new QueryObserver(client, options);
    t.after(table.subscribe(() => {}));
    const observer = new QueryObserver(client, { queryKey: tree, queryFn: async () => {
      if (failed) throw new Error('读取失败');
      return [];
    } });
    t.after(observer.subscribe(() => {}));
    const pending = invalidateDeptData(client, captureQueryIdentity(), { type: 'delete', id: 3 });
    // 部门树刷新会触发仍挂载的成员表重渲染。
    table.setOptions(options);
    await pending;
    assert.equal(reads, 0);
    assert.equal(client.getQueryState(members).isInvalidated, true);
    assert.equal(observer.getCurrentResult().isError, true);
    failed = false;
    assert.deepEqual((await observer.refetch()).data, []);
  });

  await t.test('切换部门或会话后，旧写入不能影响新身份的同名缓存', async () => {
    useAuthStore.setState({ token: 'fixture' });
    const identity = captureQueryIdentity();
    await switchDepartment(2);
    assert.equal(useAuthStore.getState().selectedDeptId, 2);
    client.setQueryData(members, '新部门');
    assert.equal(await invalidateDeptData(client, identity, { type: 'delete', id: 3 }), false);
    assert.equal(client.getQueryData(members), '新部门');
    const pending = invalidateDeptData(client, captureQueryIdentity(), { type: 'create' });
    useAuthStore.getState().logout();
    client.setQueryData(tree, '新会话');
    assert.equal(await pending, false);
    assert.equal(client.getQueryState(tree).isInvalidated, false);
  });

  await t.test('刷新中切换部门，新身份不接收旧提示或迟到的刷新结果', async t => {
    useAuthStore.setState({ token: 'fixture' });
    const late = Promise.withResolvers();
    client.setQueryData(tree, '原部门');
    const observer = new QueryObserver(client, { queryKey: tree, queryFn: () => late.promise });
    t.after(observer.subscribe(() => {}));
    const pending = invalidateDeptData(client, captureQueryIdentity(), { type: 'update' });
    await setImmediate();
    assert.equal(observer.getCurrentResult().isFetching, true);
    await switchDepartment(4);
    client.setQueryData(tree, '新部门');
    late.resolve('过期响应');
    assert.equal(await pending, false);
    await setImmediate();
    assert.equal(client.getQueryData(tree), '新部门');
  });
});
