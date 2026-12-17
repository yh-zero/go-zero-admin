import { execFile } from 'node:child_process';
import { randomBytes, randomUUID } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const name = `gozero-migrations-${randomUUID()}`;
const label = `gozero.migrations=${name}`;
const initSQL = fileURLToPath(new URL('../../go-zero-admin/data/db/init/mysql-all.sql', import.meta.url));
const password = randomBytes(32).toString('hex');
// 部分 AI 用例会拒绝非专用地址。端口已占用时直接失败，不能复用已有服务。
const extended = process.argv.includes('--with-ai');
const ports = extended ? { 3306: 13317, 6379: 16417 } : {};
const controller = new AbortController();
const { signal } = controller;
for (const event of ['SIGINT', 'SIGTERM']) {
  process.once(event, () => controller.abort());
}

async function docker(args, options = {}) {
  const { stdout } = await exec('docker', args, { signal, windowsHide: true, timeout: 30_000, ...options });
  return stdout.trim();
}

async function startContainer(image, port, args, env) {
  stage = `启动隔离 ${image}`;
  const id = await docker(['run', '--rm', '-d', '--name', `${name}-${port}`, '--label', label,
    '-p', `127.0.0.1:${ports[port] ?? ''}:${port}`, ...args, image], { env, timeout: 300_000 });
  const address = await docker(['port', id, `${port}/tcp`]);
  if (!/^127\.0\.0\.1:\d+$/.test(address) || (ports[port] && address !== `127.0.0.1:${ports[port]}`)) throw new Error('临时端口异常');
  return { id, address };
}

async function waitForDatabases(mysql, redis) {
  const deadline = Date.now() + 120_000;
  while (Date.now() < deadline) {
    // 初始化阶段的临时服务只开放套接字。用 TCP 实际认证并执行查询。
    try {
      const version = await docker(['exec', '-e', 'MYSQL_PWD', mysql.id,
        'mysql', '--protocol=tcp', '-h127.0.0.1', '-uroot', '-Nse', 'SELECT VERSION()'], {
        env: { ...process.env, MYSQL_PWD: password }, timeout: 5000,
      });
      const info = await docker(['exec', redis.id, 'redis-cli', 'INFO', 'server'], { timeout: 5000 });
      const redisVersion = /^redis_version:(8\.\d+\.\d+)$/m.exec(info)?.[1];
      if (/^9\.7\.\d+$/.test(version) && redisVersion) {
        console.log(`${name} MySQL ${version} ${mysql.address} Redis ${redisVersion} ${redis.address}`);
        return;
      }
    } catch {
      signal.throwIfAborted();
    }
    await delay(1000, undefined, { signal });
  }
  throw new Error('MySQL 或 Redis 未就绪');
}

async function testDatabase(pkg, env, cwd = new URL('../../go-zero-admin/', import.meta.url), filter = []) {
  stage = `${pkg} 数据库回归`;
  // 只输出测试名和汇总，避免命令异常、测试日志或 SQL 中的敏感数据进入 CI。
  const result = await exec('go', ['test', '-mod=readonly', '-json', '-count=1', ...filter, pkg], {
    cwd,
    env, signal, windowsHide: true, timeout: 600_000, maxBuffer: 16 * 1024 * 1024,
  }).catch(error => error);
  const events = result.stdout.trim().split(/\r?\n/).map(line => JSON.parse(line));
  const passed = events.filter(event => event.Action === 'pass' && event.Test && !event.Test.includes('/'));
  const failures = events.filter(event => ['skip', 'fail'].includes(event.Action));
  for (const { Action, Test } of failures) {
    if (/^Test\w+$/.test(Test)) console.error(`${Action} ${Test}`);
  }
  if (result instanceof Error || failures.length || !passed.length ||
      !events.some(event => event.Action === 'pass' && !event.Test)) {
    throw new Error('数据库回归未完整通过');
  }
  console.log(`${stage}通过，共 ${passed.length} 项顶层测试，无跳过。`);
}

let stage;
async function run() {
  const device = process.argv.indexOf('--device');
  if (device >= 0 && (process.argv.length !== 4 || device !== 2 || process.argv[3].startsWith('-'))) {
    stage = '--device 需要指定一个不存在的输出目录';
    throw new Error(stage);
  }
  const mysql = await startContainer('mysql:9.7', 3306, [
    '--mount', `type=bind,source=${initSQL},target=/docker-entrypoint-initdb.d/001-init.sql,readonly`,
    '--tmpfs', '/var/lib/mysql:rw,size=1g', '-e', 'MYSQL_ROOT_PASSWORD',
  ], { ...process.env, MYSQL_ROOT_PASSWORD: password });
  const redis = await startContainer('redis:8', 6379, ['--tmpfs', '/data:rw,size=64m']);
  const vector = extended && await startContainer('qdrant/qdrant:v1.20.0', 6334,
    ['--tmpfs', '/qdrant/storage:rw,size=256m', '-e', 'QDRANT__TELEMETRY_DISABLED=true']);
  stage = '等待 MySQL 9.7 和 Redis 8 就绪';
  await waitForDatabases(mysql, redis);
  const dsn = `root:${password}@tcp(${mysql.address})/`;
  const testDSN = dsn + 'gozero_admin?parseTime=true&loc=UTC';
  if (device >= 0) {
    stage = '生成设备示例副本';
    const { createDeviceExample } = await import('../../examples/device/create.mjs');
    return createDeviceExample(process.argv[device + 1], {
      testDatabase,
      env: { ...process.env, MODEL_DSN: dsn + 'gozero_admin', MYSQL_DATASOURCE: testDSN, GOZERO_ADMIN_TEST_DSN: testDSN, GOZERO_ADMIN_TEST_REDIS: redis.address },
      history: () => docker(['exec', '-e', 'MYSQL_PWD', mysql.id, 'mysqldump', '--compact', '--no-tablespaces',
        '--set-gtid-purged=OFF', '--skip-add-drop-table', 'gozero_admin', 'business_schema_migrations'],
        { env: { ...process.env, MYSQL_PWD: password } }),
    });
  }
  if (process.argv.includes('--check-models')) {
    stage = '复核初始化 SQL 与全部生成 model';
    const { stdout } = await exec('go', ['run', '-mod=readonly', './pkg/cmd/dev', 'check', 'models'], {
      cwd: new URL('../../go-zero-admin/', import.meta.url), signal, windowsHide: true, timeout: 600_000,
      env: { ...process.env, MODEL_DSN: dsn + 'gozero_admin' },
    });
    console.log(stdout.trim());
  }
  const env = { ...process.env, MYSQL_DATASOURCE: '', GOZERO_MIGRATE_TEST_DSN: dsn,
    GOZERO_ADMIN_TEST_DSN: testDSN, GOZERO_ADMIN_TEST_REDIS: redis.address,
    GOZERO_TENANT_TEST_DSN: testDSN, GOZERO_TENANT_TEST_REDIS: redis.address,
    GOZERO_APP_TEST_DSN: testDSN, GOZERO_APP_TEST_REDIS: redis.address, FILE_CLEANUP_TEST_MYSQL_DSN: testDSN };
  if (extended) {
    Object.assign(env, { GOZERO_AI_TEST_DSN: testDSN, GOZERO_AI_TEST_REDIS: redis.address, GOZERO_QDRANT_TEST_ADDR: vector.address });
    console.log(`${name} Qdrant ${vector.address}`);
  }
  // 共用一套临时库，逐包串行运行全部测试，避免新增回归因漏登记测试名而跳过。
  for (const pkg of [
    './pkg/cmd/migrate',
    './application/admin/rpc/internal/model',
    './application/admin/rpc/internal/logic/exportservice',
    './application/admin/rpc/internal/logic/roleservice',
    './application/admin/rpc/internal/logic/authservice',
    './application/admin/rpc/internal/logic/auditservice',
    './application/admin/api/internal/middleware',
    './pkg/jwtx',
    './application/app/rpc/internal/model',
    './application/file/rpc/internal/model',
    './application/tenant/rpc/internal/logic/tenantservice',
    ...(extended ? ['./pkg/vectordb', './application/ai/rpc/internal/model', './application/ai/rpc/internal/svc',
      './application/ai/rpc/internal/logic/aiservice'] : []),
  ]) {
    await testDatabase(pkg, env);
  }
}

try {
  await run();
} catch {
  console.error(`${name} ${stage}失败或中断。`);
  process.exitCode = 1;
} finally {
  try {
    // docker run 可能在返回 ID 前被中断，只按本轮唯一标签找回临时实例。
    const cleanup = { signal: undefined };
    const ids = await docker(['ps', '-aq', '--no-trunc', '--filter', `label=${label}`], cleanup);
    if (ids) await docker(['rm', '-f', ...ids.split(/\s+/)], cleanup);
  } catch {
    console.error(`未能确认临时容器 ${name} 已清理。`);
    process.exitCode = 1;
  }
}
