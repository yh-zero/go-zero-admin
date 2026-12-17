import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { createServer } from 'vite';
import { requiredWritePermission } from '../src/utils/permissions.ts';

test('前端页面与完整初始化菜单一致，隐藏子页只继承所声明的父菜单', async t => {
  const server = await createServer({ configFile: false, envFile: false, logLevel: 'error',
    optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, watch: null, ws: false } });
  t.after(() => server.close());
  const { pages, pageLinks, hiddenPageLinks } = await server.ssrLoadModule('/src/router/registry.ts');
  const { getAccessiblePagePaths, isPageAccessible, pageMenuPath } = await server.ssrLoadModule('/src/router/menuRoutes.ts');
  const sql = await readFile(new URL('../../go-zero-admin/data/db/init/mysql-all.sql', import.meta.url), 'utf8');
  const seeds = [...sql.matchAll(/INSERT(?: IGNORE)? INTO `sys_menu`[^;]+;/gi)]
    .flatMap(([insert]) => [...insert.matchAll(/\(\s*\d+,\s*\d+,\s*'[^']*',\s*'([^']+)',\s*2,\s*'([^']+)',\s*'([^']*)'/g)])
    .map(([, name, path, component]) => ({ name, path, component }));
  const sorted = links => links.toSorted((a, b) => a.path.localeCompare(b.path));
  assert.deepEqual(sorted(seeds), sorted(pageLinks.map(({ name, path }) => ({ name, path, component: name }))));
  const paths = new Set(pageLinks.map(link => link.path));
  assert.equal(paths.size, pageLinks.length);
  assert.deepEqual(new Set([...pageLinks, ...hiddenPageLinks].map(link => link.name)), new Set(Object.keys(pages)));
  for (const link of hiddenPageLinks) {
    assert.ok(paths.has(link.menuPath), link.menuPath);
    const path = link.path.replaceAll(/:\w+/g, '123');
    assert.equal(pageMenuPath(path), link.menuPath);
    assert.ok(isPageAccessible(path, new Set([link.menuPath])));
    assert.ok(!isPageAccessible(path, new Set(['/dashboard'])));
    if (link.path.includes(':id')) {
      for (const invalid of ['0', '-1', '01', 'abc', '1.2', '1/extra']) {
        assert.notEqual(pageMenuPath(link.path.replace(':id', invalid)), link.menuPath);
      }
    }
  }
  const personal = getAccessiblePagePaths([]);
  assert.ok(isPageAccessible('/sys/notifications', personal));
  assert.ok(!isPageAccessible('/sys/user', personal));
  // 模拟新增业务页，防止匹配逻辑退回只识别已有模块的路径。
  hiddenPageLinks.push({ name: 'example', path: '/sys/example/:id/history', menuPath: '/sys/example', title: '历史' });
  assert.equal(pageMenuPath('/sys/example/12/history'), '/sys/example');
  assert.ok(!isPageAccessible('/sys/example/0/history', new Set(['/sys/example'])));
});

test('通知、导出管理写入需要各自权限，本人已读与查看通知不依赖管理权限', () => {
  assert.equal(requiredWritePermission('POST', '/sys/export/tasks'), 'sys:export:manage');
  assert.equal(requiredWritePermission('POST', '/sys/notification'), 'sys:notification:manage');
  assert.equal(requiredWritePermission('POST', '/sys/notification/45/offline'), 'sys:notification:manage');
  assert.equal(requiredWritePermission('POST', '/sys/notification/my/read'), undefined);
  assert.equal(requiredWritePermission('GET', '/sys/notification/my'), undefined);
});
