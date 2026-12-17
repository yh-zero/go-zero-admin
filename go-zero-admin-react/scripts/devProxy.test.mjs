import assert from 'node:assert/strict';
import { mkdtemp, rmdir } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import config from '../vite.config.ts';

test('开发和演示模式使用各自的代理目标，显式配置优先', async t => {
  // 避免开发者的 .env.local 影响默认值验证。
  const cwd = process.cwd();
  const previous = process.env.VITE_API_PROXY_TARGET;
  const dir = await mkdtemp(join(tmpdir(), 'go-zero-admin-vite-'));
  t.after(async () => {
    process.chdir(cwd);
    if (previous === undefined) delete process.env.VITE_API_PROXY_TARGET;
    else process.env.VITE_API_PROXY_TARGET = previous;
    await rmdir(dir);
  });
  process.chdir(dir);
  delete process.env.VITE_API_PROXY_TARGET;
  function check(mode, target) {
    const { proxy } = config({ mode, command: 'serve' }).server;
    for (const route of ['/v1', '/ping']) assert.equal(proxy[route].target, target);
  }
  check('development', 'http://127.0.0.1:7001');
  check('demo', 'http://127.0.0.1:18080');
  process.env.VITE_API_PROXY_TARGET = 'http://127.0.0.1:18081';
  for (const mode of ['development', 'demo']) check(mode, process.env.VITE_API_PROXY_TARGET);
});
