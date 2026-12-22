import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { arch, cpus, platform, release, totalmem } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { parseArgs } from 'node:util';
import { aggregate, compare, dockerMetrics, dockerSetup, markdown, readGo } from './quickstart-benchmark-report.mjs';

const root = resolve(import.meta.dirname, '../..');
const caller = process.env.GOZERO_DEV_CALLER || process.cwd();
const archive = join(root, 'dist', 'benchmarks');
const started = new Date().toISOString();
const runID = started.replaceAll(/[-:.]/g, '') + '-' + randomUUID().slice(0, 8);
const read = path => JSON.parse(readFileSync(path, 'utf8'));
const call = (file, args, options = {}) => execFileSync(file, args, {
  cwd: root, windowsHide: true, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'], ...options,
})?.trim();

function parseConfig(mode, values) {
  const db = ['database', 'full'].includes(mode);
  const docker = ['docker', 'full'].includes(mode);
  assert(db || docker || mode === 'quick', '请选择 quick、database、docker、full 或 compare');
  function integer(key, fallback, min, max) {
    const n = values[key] ?? String(fallback);
    assert(/^\d+$/.test(n) && Number(n) >= min && Number(n) <= max, '参数范围错误 ' + key);
    return Number(n);
  }
  const config = { mode, runs: integer('runs', 1, 1, 10), database: db, docker };
  if (mode !== 'docker') config.samples = integer('samples', 50, 1, 10000);
  else assert(!values.samples, 'Docker 轻载固定采样 50 轮');
  if (db) {
    config.users = integer('users', 0, 0, 1_000_000);
    config.departments = integer('departments', 0, 0, 1000);
    config.auditRows = integer('audit-rows', 0, 0, 10_000_000);
  } else assert(!['users', 'departments', 'audit-rows'].some(k => k in values), '造数仅适用于 database 或 full');
  if (docker) {
    config.example = Boolean(values['module-example']);
    config.idleSeconds = Number(process.env.GOZERO_MEASURE_IDLE_SECONDS ?? 10);
    assert(Number.isInteger(config.idleSeconds) && config.idleSeconds > 0 && config.idleSeconds <= 3600);
    if (values.concurrency !== undefined) {
      assert(/^[1-8](,[1-8])*$/.test(values.concurrency), '每档仅支持 1 到 8 个会话');
      config.concurrency = values.concurrency.split(',').map(Number);
      assert(config.concurrency.every((n, i, a) => i === 0 || n > a[i - 1]), '并发档位须递增');
      config.duration = integer('duration', 10, 5, 120);
    } else assert(!values.duration, '持续时间需同时指定并发档位');
  } else assert(!['concurrency', 'duration', 'module-example'].some(k => k in values), 'HTTP 参数仅适用于 docker 或 full');
  return config;
}

function recordParallelism(environment, value) {
  environment.gomaxprocs ??= value;
  assert.equal(environment.gomaxprocs, value, '各轮的 Go 并行度不一致');
}

// 即使后续包或容器清理失败也保留已校验的基准行，不能把非零退出当成完整测量。
export function archiveGo({ stdout, status, error }, report, path) {
  if (error) throw error;
  if (status !== 0) report.exitCode = status;
  const lines = [];
  try {
    const result = readGo(stdout, report.config, lines);
    assert.equal(status, 0, 'Go 基准进程未正常结束');
    return result;
  } finally {
    if (lines.length) writeFileSync(path, lines.join('\n') + '\n', { flag: 'wx' });
  }
}

function readMeasurement(file) {
  const report = read(file);
  // 旧报告从原始样本核实并行度，不改写归档。
  if (report.kind === 'measurement' && report.status === 'passed' && report.config.mode !== 'docker' &&
      !report.environment.gomaxprocs) {
    for (let i = 1; i <= report.runs.length; i++) {
      const path = join(dirname(file), 'raw', i + '-go.txt');
      assert(existsSync(path), '旧报告缺少核实 Go 并行度所需的原始样本');
      recordParallelism(report.environment, readGo(readFileSync(path, 'utf8'), report.config).gomaxprocs);
    }
  }
  return report;
}

function lookup(input) {
  const file = resolve(caller, input);
  if (existsSync(file)) return readMeasurement(statSync(file).isDirectory() ? join(file, 'report.json') : file);
  assert(/^[\w.-]+$/.test(input), '报告路径不存在');
  const matches = [];
  for (const entry of readdirSync(archive, { withFileTypes: true })) {
    const path = join(archive, entry.name, 'report.json');
    if (!entry.isDirectory() || !existsSync(path)) continue;
    const report = read(path);
    if (report.kind === 'measurement' && [entry.name, report.source.tag, report.source.commit].includes(input)) matches.push(path);
  }
  assert(matches.length === 1, '归档版本不存在或有多份记录，请指定报告路径');
  return readMeasurement(matches[0]);
}

function port() {
  return new Promise((accept, reject) => {
    const server = createServer().once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      server.close(() => accept(String(port)));
    });
  });
}

function source() {
  const git = args => call('git', args);
  const commit = git(['rev-parse', 'HEAD']);
  const tag = git(['tag', '--points-at', 'HEAD']).split('\n').find(t => /^v[\d.]+(?:-[\w.-]+)?$/.test(t));
  const dirty = !!git(['status', '--porcelain']);
  return { commit, tag: dirty ? undefined : tag, dirty };
}

async function measure(config, directory) {
  const report = { schema: 1, kind: 'measurement', started, source: source(), config, runs: [], status: 'failed' };
  const environment = report.environment = {
    os: platform(), release: release(), arch: arch(), node: process.version,
    cpu: cpus()[0].model.trim(), logicalCPUs: cpus().length, memoryBytes: totalmem(),
  };
  const raw = join(directory, 'raw');
  mkdirSync(raw);
  report.failure = 'environment';
  try {
    if (config.mode !== 'docker') {
      environment.go = call('go', ['version'], { cwd: join(root, 'go-zero-admin') });
      environment.pwsh = call('pwsh', ['-NoProfile', '-Command', '$PSVersionTable.PSVersion.ToString()']);
    }
    if (config.docker || config.database) {
      environment.engine = call('docker', ['info', '--format', '{{.ServerVersion}} {{.NCPU}} {{.MemTotal}} {{.Driver}}']);
      if (config.docker) environment.compose = call('docker', ['compose', 'version', '--short']);
    }
    for (let i = 1; i <= config.runs; i++) {
      const metrics = {};
      const run = { metrics };
      console.log('基准', config.mode, i, '/', config.runs);
      if (config.mode !== 'docker') {
        report.failure = 'go';
        const args = ['-NoProfile', '-File', 'go-zero-admin/data/scripts/benchmark.ps1', '-Samples', String(config.samples)];
        if (config.database) args.push('-Database', '-Users', String(config.users), '-Departments', String(config.departments),
          '-AuditRows', String(config.auditRows));
        const output = spawnSync('pwsh', args, { cwd: root, windowsHide: true, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] });
        const result = archiveGo(output, report, join(raw, i + '-go.txt'));
        recordParallelism(environment, result.gomaxprocs);
        Object.assign(metrics, result.metrics);
        if (result.db) {
          const { mysql, redis, storage, mysqlImage, redisImage } = result.db;
          const db = { mysql, redis, storage, mysqlImage, redisImage };
          if (environment.db) assert.deepEqual(db, environment.db);
          environment.db = db;
        }
      }
      if (config.docker) {
        report.failure = 'docker';
        const path = join(raw, i + '-docker.json');
        const args = ['.github/scripts/docker-quickstart.mjs', '--measure'];
        if (config.example) args.push('--module-example');
        const webPort = await port();
        let storagePort;
        do { storagePort = await port(); } while (storagePort === webPort);
        call(process.execPath, args, {
          stdio: 'inherit', env: { ...process.env, GOZERO_DEMO_PORT: webPort, GOZERO_DEMO_STORAGE_PORT: storagePort,
            GOZERO_BUILD_REVISION: report.source.commit + (report.source.dirty ? '-dirty' : ''),
            GOZERO_BUILD_VERSION: report.source.tag || report.source.commit.slice(0, 12) + (report.source.dirty ? '-dirty' : ''),
            GOZERO_BENCH_RAW: path,
            GOZERO_BENCH_LEVELS: (config.concurrency || []).join(','), GOZERO_BENCH_DURATION: String(config.duration || 0) },
        });
        const data = read(path);
        assert.deepEqual(data.load?.map(stage => stage.sessions) || [], config.concurrency || []);
        Object.assign(metrics, dockerMetrics(data));
        if (data.load.some(stage => stage.summary.ok !== stage.summary.sent)) report.requestFailures = true;
        const setup = dockerSetup(data);
        if (environment.stack) assert.deepEqual(environment.stack, setup);
        environment.stack = setup;
      }
      report.runs.push(run);
    }
    report.failure = 'aggregate';
    report.metrics = aggregate(report.runs);
    delete report.failure;
    report.status = report.requestFailures ? 'degraded' : 'passed';
  } catch (error) {
    if (Number.isInteger(error.status)) report.exitCode = error.status;
    if (error.code === 'ENOENT') report.missingExecutable = true;
    console.error('基准未完成，阶段', report.failure, '，请检查工具、环境及测量项是否完整。');
  }
  report.finished = new Date().toISOString();
  return report;
}

async function main() {
  const options = Object.fromEntries(['out', 'samples', 'users', 'departments', 'audit-rows', 'concurrency', 'duration', 'runs']
    .map(name => [name, { type: 'string' }]));
  options['module-example'] = { type: 'boolean' };
  const { positionals: [mode, ...args], values } = parseArgs({ options, allowPositionals: true });
  const directory = values.out ? resolve(caller, values.out) : join(archive, runID);
  let result, config;
  if (mode === 'compare') {
    assert(args.length === 2 && Object.keys(values).every(key => key === 'out'), 'compare 需要两份报告');
    result = compare(lookup(args[0]), lookup(args[1]));
  } else {
    assert.equal(args.length, 0);
    config = parseConfig(mode, values);
  }
  if (existsSync(directory)) assert(!readdirSync(directory).length, '输出目录非空，拒绝覆盖');
  else mkdirSync(directory, { recursive: true });
  result ??= await measure(config, directory);
  writeFileSync(join(directory, 'report.json'), JSON.stringify(result, null, 2) + '\n', { flag: 'wx' });
  writeFileSync(join(directory, 'report.md'), markdown(result), { flag: 'wx' });
  console.log(result.status, join(directory, 'report.md'));
  if (result.status !== 'passed') process.exitCode = 1;
}

if (process.argv[1] && import.meta.filename === resolve(process.argv[1])) main().catch(error => {
  console.error(error.code === 'ERR_ASSERTION' && !error.generatedMessage ? error.message : '参数或报告无效，检查路径及运行环境。');
  process.exitCode = 1;
});
