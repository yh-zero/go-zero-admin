import { execFile } from 'node:child_process';
import { randomBytes, randomUUID } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const name = `gozero-migrations-${randomUUID()}`;
const initSQL = fileURLToPath(new URL('../../go-zero-admin/data/db/init/mysql-all.sql', import.meta.url));
const password = randomBytes(32).toString('hex');
const controller = new AbortController();
const { signal } = controller;
for (const event of ['SIGINT', 'SIGTERM']) {
  process.once(event, () => controller.abort());
}

async function docker(args, options = {}) {
  const { stdout } = await exec('docker', args, { signal, timeout: 30_000, ...options });
  return stdout.trim();
}

async function waitForMySQL(id) {
  const deadline = Date.now() + 120_000;
  while (Date.now() < deadline) {
    // 初始化阶段的临时服务只开放套接字。用 TCP 实际认证并执行查询。
    try {
      const version = await docker(['exec', '-e', 'MYSQL_PWD', id,
        'mysql', '--protocol=tcp', '-h127.0.0.1', '-uroot', '-Nse', 'SELECT VERSION()'], {
        env: { ...process.env, MYSQL_PWD: password }, timeout: 5000,
      });
      if (/^9\.7\.\d+/.test(version)) return version;
    } catch {
      signal.throwIfAborted();
    }
    await delay(1000, undefined, { signal });
  }
  throw new Error('MySQL 未就绪');
}

async function testDatabase(port, args, required = []) {
  const dsn = `root:${password}@tcp(127.0.0.1:${port})/`;
  // 只输出测试名和汇总，避免命令异常、测试日志或 SQL 中的敏感数据进入 CI。
  const result = await exec('go', ['test', '-json', '-count=1', ...args], {
    cwd: new URL('../../go-zero-admin/', import.meta.url),
    env: { ...process.env, MYSQL_DATASOURCE: '', GOZERO_MIGRATE_TEST_DSN: dsn,
      GOZERO_ADMIN_TEST_DSN: dsn + 'gozero_admin?parseTime=true&loc=UTC' },
    signal, timeout: 600_000, maxBuffer: 16 * 1024 * 1024,
  }).catch(error => error);
  const events = result.stdout.trim().split(/\r?\n/).map(line => JSON.parse(line));
  const passed = events.filter(event => event.Action === 'pass' && event.Test);
  const failures = events.filter(event => ['skip', 'fail'].includes(event.Action));
  for (const { Action, Test } of failures) {
    if (/^Test\w+$/.test(Test)) console.error(`${Action} ${Test}`);
  }
  if (result instanceof Error || failures.length || !passed.length ||
      required.some(name => !passed.some(event => event.Test === name)) ||
      !events.some(event => event.Action === 'pass' && !event.Test)) {
    throw new Error('数据库回归未完整通过');
  }
  console.log(`${stage}通过，共 ${passed.length} 项，无跳过。`);
}

let stage = '启动隔离 MySQL';
let id;
try {
  id = await docker(['run', '--rm', '-d', '--name', name, '--label', `gozero.migrations=${name}`,
    '--mount', `type=bind,source=${initSQL},target=/docker-entrypoint-initdb.d/001-init.sql,readonly`,
    '--tmpfs', '/var/lib/mysql:rw,size=1g', '-p', '127.0.0.1::3306', '-e', 'MYSQL_ROOT_PASSWORD', 'mysql:9.7'], {
    env: { ...process.env, MYSQL_ROOT_PASSWORD: password }, timeout: 300_000,
  });
  stage = '核对临时端口';
  const binding = await docker(['port', id, '3306/tcp']);
  const [, port] = /^127\.0\.0\.1:(\d+)$/.exec(binding);
  stage = '等待 MySQL 9.7 认证就绪';
  const version = await waitForMySQL(id);
  console.log(`${name} MySQL ${version} ${binding}`);
  stage = '迁移回归';
  await testDatabase(port, ['./pkg/cmd/migrate']);
  stage = '保留期、通知查询、导出与批量授权回归';
  // 常规 Go 测试没有隔离数据库，这些场景需在此显式执行并检查没有跳过。
  const tests = [
    'TestAuditFiltersAndRetention', 'TestCleanupRequiresReadySchema', 'TestExportTaskOwnerDepartmentAndDownloadScope',
    'TestExportWhileAppendingAudit', 'TestExportUsersMatchesScope', 'TestExportClaimRecovery',
    'TestNotificationQueryCountsAndScope', 'TestNotificationAudienceReads',
    'TestNotificationRetentionScopeAndBatch', 'TestNotificationRetentionIndexes',
    'TestNotificationRetentionRollbackAndConcurrentMarkRead', 'TestNotificationRetentionConcurrentWorkers',
    'TestReplaceUserRolesBatches', 'TestReplaceRoleMenusBatches', 'TestUserRolesPolicyRollbackAndCache', 'TestSharedMenuAssignmentQueries',
  ];
  await testDatabase(port, [`-run=^(${tests.join('|')})$`, './application/admin/rpc/internal/model',
    './application/admin/rpc/internal/logic/exportservice'], tests);
} catch {
  console.error(`${name} ${stage}失败或中断。`);
  process.exitCode = 1;
} finally {
  try {
    // docker run 可能在返回 ID 前被中断，只按本轮唯一标签找回该实例。
    const cleanup = { signal: undefined };
    id ||= await docker(['ps', '-aq', '--no-trunc', '--filter', `label=gozero.migrations=${name}`], cleanup);
    if (id) await docker(['rm', '-f', id], cleanup);
  } catch {
    console.error(`未能确认临时容器 ${name} 已清理。`);
    process.exitCode = 1;
  }
}
