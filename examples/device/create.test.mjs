import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { prepareSources, projectFiles } from './create.mjs';

const releaseMigrations = ['up', 'down'].map(direction => `go-zero-admin/data/db/migrations/000003_v1_0_1.${direction}.sql`);

test('副本包含未暂存的源码与迁移，跳过已删除文件、备份和运行配置', t => {
  const cwd = mkdtempSync(join(tmpdir(), 'gozero-device-files-'));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  const git = (...args) => execFileSync('git', args, { cwd, windowsHide: true });
  const write = file => {
    mkdirSync(dirname(join(cwd, file)), { recursive: true });
    writeFileSync(join(cwd, file), 'fixture');
  };
  git('init', '-q');
  const keep = [
    'compose.yaml', 'compose.files.yaml',
    'go-zero-admin/data/db/init/mysql-all.sql', 'go-zero-admin/.env.local.example',
    'go-zero-admin-react/.env.example', 'go-zero-admin/docker/nginx/conf.d/.gitkeep',
    'go-zero-admin/docker/tenant-stack/tenant.conf.template', 'go-zero-admin/docker/etc/ai-rpc.yaml',
  ];
  const removed = 'go-zero-admin/application/ai/rpc/old.go';
  [removed, ...keep, 'go-zero-admin/data/db/init/20261117/full.sql', 'go-zero-admin/data/db/init/snapshot.json',
    'go-zero-admin/.env.local', 'go-zero-admin/.mcp.json', 'go-zero-admin/docker/tenant-stack/.env.t1',
    'go-zero-admin/docker/nginx/conf.d/gozero-t-t2.conf', 'go-zero-admin/docker/tenant-stack/state/example.env',
    'go-zero-admin/docker/observability/alertmanager/alertmanager.local.yml', 'go-zero-admin/docker/etc/api.local.yaml',
    'go-zero-admin/application/ai/rpc/etc/private.yaml', 'go-zero-admin/docker/etc/credentials.yaml',
    'go-zero-admin-react/public/private.json', 'go-zero-admin-react/.env.production', 'examples/device/web/.env.local'].forEach(write);
  git('add', '-f', '--', '.');
  rmSync(join(cwd, removed));
  const added = [
    'compose.ai.yaml',
    'go-zero-admin/application/ai/rpc/desc/ai.proto', 'go-zero-admin/application/ai/rpc/internal/model/gateway.go',
    'go-zero-admin/application/admin/api/desc/sys/ai.api', ...releaseMigrations,
    'go-zero-admin-react/src/pages/ai/ai.module.css',
    'go-zero-admin-react/src/pages/ai/AiApps.tsx', 'examples/device/backend/api/device.go',
  ];
  [...added, 'compose.link.local.yaml', 'go-zero-admin/application/ai/rpc/etc/debug.yaml', 'go-zero-admin/docker/etc/local.yaml',
    'go-zero-admin-react/src/.tmp_example/debug.ts', 'go-zero-admin-react/src/secrets.local.ts'].forEach(write);
  assert.deepEqual(projectFiles(cwd).sort(), [...keep, ...added].sort());
});

test('设备示例源文件可以在新目录组装，重复运行不得覆盖开发者副本', t => {
  const temp = mkdtempSync(join(tmpdir(), 'gozero-device-'));
  t.after(() => rmSync(temp, { recursive: true, force: true }));
  const { out, backend, sql } = prepareSources(join(temp, 'project'));
  const api = join(backend, 'application/admin/api/desc/admin.api');
  const content = readFileSync(api, 'utf8');
  assert.match(content, /import "sys\/device\.api"/);
  assert(existsSync(join(sql, '000002_device_permissions.up.sql')));
  assert(existsSync(join(out, 'go-zero-admin-react/src/pages/device/index.tsx')));
  assert(existsSync(join(out, 'go-zero-admin-react/src/pages/ai/ai.module.css')));
  assert(existsSync(join(out, 'compose.ai.yaml')));
  for (const file of releaseMigrations) assert(existsSync(join(out, file)), file);
  for (const path of ['go-zero-admin/.env.local', 'go-zero-admin/.mcp.json', 'go-zero-admin-react/node_modules',
    '.ai-context/go-zero/.git', 'go-zero-admin/data/db/init/20261117', 'go-zero-admin/docker/tenant-stack/.env.t1']) {
    assert(!existsSync(join(out, path)), path);
  }
  assert.throws(() => prepareSources(out), /目录已存在/);
  assert.equal(readFileSync(api, 'utf8'), content);
});
