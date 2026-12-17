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
    '-p', `127.0.0.1::${port}`, ...args, image], { env, timeout: 300_000 });
  const address = await docker(['port', id, `${port}/tcp`]);
  if (!/^127\.0\.0\.1:\d+$/.test(address)) throw new Error('临时端口异常');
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

async function testDatabase(pkg, env) {
  stage = `${pkg} 数据库回归`;
  // 只输出测试名和汇总，避免命令异常、测试日志或 SQL 中的敏感数据进入 CI。
  const result = await exec('go', ['test', '-json', '-count=1', pkg], {
    cwd: new URL('../../go-zero-admin/', import.meta.url),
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
try {
  const mysql = await startContainer('mysql:9.7', 3306, [
    '--mount', `type=bind,source=${initSQL},target=/docker-entrypoint-initdb.d/001-init.sql,readonly`,
    '--tmpfs', '/var/lib/mysql:rw,size=1g', '-e', 'MYSQL_ROOT_PASSWORD',
  ], { ...process.env, MYSQL_ROOT_PASSWORD: password });
  const redis = await startContainer('redis:8', 6379, ['--tmpfs', '/data:rw,size=64m']);
  stage = '等待 MySQL 9.7 和 Redis 8 就绪';
  await waitForDatabases(mysql, redis);
  const dsn = `root:${password}@tcp(${mysql.address})/`;
  const testDSN = dsn + 'gozero_admin?parseTime=true&loc=UTC';
  const env = { ...process.env, MYSQL_DATASOURCE: '', GOZERO_MIGRATE_TEST_DSN: dsn,
    GOZERO_ADMIN_TEST_DSN: testDSN, GOZERO_ADMIN_TEST_REDIS: redis.address,
    GOZERO_APP_TEST_DSN: testDSN, GOZERO_APP_TEST_REDIS: redis.address, FILE_CLEANUP_TEST_MYSQL_DSN: testDSN };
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
  ]) {
    await testDatabase(pkg, env);
  }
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
