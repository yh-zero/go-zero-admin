import assert from 'node:assert/strict';
import test from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { QueryObserver } from '@tanstack/react-query';
import { createServer } from 'vite';
import { queryKeys } from '../src/utils/queryKeys.ts';

test('导出和字典写入按当前身份取消旧查询，只重读活跃列表', async t => {
  const previous = globalThis.window;
  const storage = { getItem: () => null, setItem() {}, removeItem() {} };
  globalThis.window = { localStorage: storage, sessionStorage: storage, addEventListener() {} };
  t.after(() => { globalThis.window = previous; });
  const server = await createServer({ configFile: false, envFile: false, logLevel: 'error',
    optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, watch: null, ws: false } });
  t.after(() => server.close());
  const { useAuthStore } = await server.ssrLoadModule('/src/stores/auth.ts');
  const { queryClient: client } = await server.ssrLoadModule('/src/utils/queryClient.ts');
  const { captureQueryIdentity, invalidateExportTasks, invalidateDictData, invalidateMenuData } = await server.ssrLoadModule('/src/utils/queryInvalidation.ts');
  const exportsKey = [queryKeys.exportTasks, 1, undefined];
  t.afterEach(() => client.clear());

  await t.test('先读空任务列表，跨页创建后立即返回也重新读取', async () => {
    let calls = 0;
    const options = { queryKey: exportsKey, queryFn: async () => ++calls === 1 ? [] : [12] };
    assert.deepEqual(await client.fetchQuery(options), []);
    assert.equal(await invalidateExportTasks(client, captureQueryIdentity()), true);
    assert.equal(calls, 1);
    assert.deepEqual(await client.fetchQuery(options), [12]);
    assert.equal(calls, 2);
  });

  await t.test('导出列表首次读取尚未返回，写后不能被旧响应覆盖', async t => {
    const old = Promise.withResolvers();
    let calls = 0;
    const observer = new QueryObserver(client, { queryKey: exportsKey, queryFn: () => ++calls === 1 ? old.promise : [13] });
    t.after(observer.subscribe(() => {}));
    assert.equal(await invalidateExportTasks(client, captureQueryIdentity()), true);
    old.resolve([]);
    await setImmediate();
    assert.equal(calls, 2);
    assert.deepEqual(client.getQueryData(exportsKey), [13]);
  });

  await t.test('改字典编码后不再读取旧编码，列表重新读取', async t => {
    const detail = [queryKeys.dicts, 'detail', 'old-code'];
    const list = [queryKeys.dicts, 'list', { page: 1 }];
    const reads = [];
    for (const key of [detail, list, exportsKey]) {
      client.setQueryData(key, []);
      t.after(new QueryObserver(client, { queryKey: key, queryFn: async () => reads.push(key) }).subscribe(() => {}));
    }
    assert.ok(await invalidateDictData(client, captureQueryIdentity()));
    assert.deepEqual(reads, [list]);
    assert.ok(client.getQueryState(detail).isInvalidated);
  });

  await t.test('切换部门后旧操作不能取消新身份同名请求', async () => {
    const identity = captureQueryIdentity();
    useAuthStore.getState().setDepartment(7);
    useAuthStore.getState().setPermCodes(['sys:menu:edit']);
    assert.equal(await invalidateMenuData(client, identity), false);
    assert.deepEqual(useAuthStore.getState().permCodes, ['sys:menu:edit']);
    const fresh = Promise.withResolvers();
    const pending = client.fetchQuery({ queryKey: exportsKey, queryFn: () => fresh.promise });
    assert.equal(await invalidateExportTasks(client, identity), false);
    fresh.resolve([14]);
    assert.deepEqual(await pending, [14]);
    assert.equal(client.getQueryState(exportsKey).isInvalidated, false);
  });
});
