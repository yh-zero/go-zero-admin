import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';

test('平台和租户共用的 Nginx 为客户端和上游连接预留容量', () => {
  const nginx = readFileSync('go-zero-admin/docker/nginx/nginx.conf', 'utf8');
  assert.match(nginx, /events\s*\{\s*worker_connections\s+4096;/);
  assert.match(nginx, /include\s+\/etc\/nginx\/conf\.d\/\*\.conf;/);
});

// 在临时目录解析公开模板，既不加载本机 .env，也不启动容器。
test('基础版和可叠加扩展的服务、客户端开关与凭据隔离', t => {
  const root = mkdtempSync(join(tmpdir(), 'gozero-compose-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const path of ['compose.yaml', 'compose.files.yaml', 'compose.ai.yaml',
    'go-zero-admin/docker/quickstart/images.yaml', 'go-zero-admin/docker-compose.yml']) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    copyFileSync(path, join(root, path));
  }
  const platform = join(root, 'go-zero-admin');
  const fixture = 'AI_CONNECTION_KEY=fixture\nAI_CUSTOM_KEY=custom\nAPP_SMTP_PASSWORD=mail\n' +
    'GOZERO_AI_USER_CONCURRENT=2\nGOZERO_AI_APP_CONCURRENT=10\nGOZERO_AI_USER_DAILY=50\n' +
    'GOZERO_AI_CONTENT_RETENTION_DAYS=90\nGOZERO_AI_CALL_RETENTION_DAYS=365\n' +
    'GOZERO_TENANT_AI_ALLOWED_BASES=https://dify.example.test/v1\nGOZERO_TENANT_AI_USER_CONCURRENT=3\n';
  writeFileSync(join(root, '.env'), fixture);
  writeFileSync(join(platform, '.env.local'), fixture);
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^(AI_|GOZERO_(TENANT_)?AI_|APP_SMTP_|COMPOSE_)/i.test(key)));
  const checkAiConfig = services => {
    assert.equal(services['admin-rpc'].environment.GOZERO_AI_CONTENT_RETENTION_DAYS, '90');
    assert.equal(services['admin-rpc'].environment.GOZERO_AI_CALL_RETENTION_DAYS, '365');
    if (services['ai-rpc']) {
      const limits = services['ai-rpc'].environment;
      assert.equal(limits.GOZERO_AI_USER_CONCURRENT, '2');
      assert.equal(limits.GOZERO_AI_APP_CONCURRENT, '10');
      assert.equal(limits.GOZERO_AI_USER_DAILY, '50');
    }
  };
  const config = (cwd, ...args) => JSON.parse(execFileSync('docker', [
    'compose', ...args, 'config', '--format', 'json',
  ], { cwd, env, encoding: 'utf8' })).services;
  for (const files of [false, true]) {
    for (const ai of [false, true]) {
      const args = ['-f', 'compose.yaml'];
      if (files) args.push('-f', 'compose.files.yaml');
      if (ai) args.push('-f', 'compose.ai.yaml');
      const services = config(root, ...args);
      checkAiConfig(services);
      assert(services.web.ulimits.nofile.soft > 4096);
      const names = ['web', 'api', 'admin-rpc', 'mysql', 'redis'];
      if (files) names.push('file-rpc', 'rustfs', 'storage-init');
      if (ai) names.push('ai-rpc');
      assert.deepEqual(Object.keys(services).sort(), names.sort());
      assert.equal(services.api.environment.GOZERO_DISABLE_AI_SERVICE, String(!ai));
      assert.equal(services.api.environment.GOZERO_DISABLE_FILE_SERVICE, String(!files));
      assert.equal(services['admin-rpc'].environment.GOZERO_DISABLE_FILE_SERVICE, String(!files));
      for (const [name, service] of Object.entries(services)) {
        assert.equal(Boolean(service.environment?.AI_CONNECTION_KEY), name === 'ai-rpc');
        assert(!service.environment?.APP_SMTP_PASSWORD);
      }
      if (ai) {
        assert.equal(services['ai-rpc'].build.target, 'ai');
        assert.equal(services.api.depends_on['ai-rpc'].condition, 'service_healthy');
        assert(!services['ai-rpc'].ports?.length);
      }
    }
  }
  const full = config(platform, '--env-file', '.env.local', '-f', 'docker-compose.yml');
  checkAiConfig(full);
  assert.equal(full['tenant-rpc'].environment.GOZERO_TENANT_AI_USER_CONCURRENT, '3');
  assert.equal(full['tenant-rpc'].environment.GOZERO_TENANT_AI_ALLOWED_BASES, 'https://dify.example.test/v1');
  assert(full.nginx.ulimits.nofile.soft > 4096);
  for (const [name, service] of Object.entries(full)) {
    assert.equal(Boolean(service.environment?.AI_CONNECTION_KEY), name === 'ai-rpc');
    assert.equal(Boolean(service.environment?.AI_CUSTOM_KEY), name === 'ai-rpc');
    assert.equal(Boolean(service.environment?.APP_SMTP_PASSWORD), name === 'app-rpc');
  }
});
