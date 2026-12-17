import assert from 'node:assert/strict';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { prepareSources } from './create.mjs';

test('设备示例源文件可以在新目录组装，重复运行不得覆盖开发者副本', t => {
  const temp = mkdtempSync(join(tmpdir(), 'gozero-device-'));
  t.after(() => rmSync(temp, { recursive: true, force: true }));
  const { out, backend, sql } = prepareSources(join(temp, 'project'));
  const api = join(backend, 'application/admin/api/desc/admin.api');
  const content = readFileSync(api, 'utf8');
  assert.match(content, /import "sys\/device\.api"/);
  assert(existsSync(join(sql, '000002_device_permissions.up.sql')));
  assert(existsSync(join(out, 'go-zero-admin-react/src/pages/device/index.tsx')));
  for (const path of ['go-zero-admin/.env.local', 'go-zero-admin-react/node_modules', '.ai-context/go-zero/.git']) {
    assert(!existsSync(join(out, path)), path);
  }
  assert.throws(() => prepareSources(out), /目录已存在/);
  assert.equal(readFileSync(api, 'utf8'), content);
});
