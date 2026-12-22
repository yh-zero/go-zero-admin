import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { setImmediate as nextTurn } from 'node:timers/promises';
import { archiveGo } from './quickstart-benchmark.mjs';
import { aggregate, compare, dockerSetup, markdown, readGo } from './quickstart-benchmark-report.mjs';
import { measureExtension, measureLoad, readSample, summarize } from './quickstart-measure.mjs';

const names = ['AdminAuthorization/Load64', 'AdminAuthorization/AllowLast', 'AdminAuthorization/DenyOtherDept', 'AdminHTTPPing'];
const output = names.map(name => 'Benchmark' + name + '-16  50   0.95 ns/op  240 B/op  1 allocs/op').join('\n') + '  12.5 us/p95';
const fixture = { schema: 1, kind: 'measurement', status: 'passed', config: { mode: 'quick', runs: 1 },
  environment: { cpu: 'example', gomaxprocs: 16 }, runs: [{ metrics: { latency: 10, error: 0 } }],
  metrics: { latency: 10, error: 0 }, source: { commit: 'a'.repeat(40) } };

test('仅保留已知 Go 指标，拒绝缺项、重复、非数值、缺少数据库样本', () => {
  const config = { samples: 50, database: false };
  const result = readGo('private text\n' + output + '\nPASS', config);
  assert.equal(result.lines.join('\n'), output);
  assert.equal(result.gomaxprocs, 16);
  assert.equal(readGo(output.replaceAll('-16', ''), config).gomaxprocs, 1);
  assert.throws(() => readGo(output.replace('-16', '-2'), config), /并行度/);
  assert.equal(result.metrics['AdminHTTPPing us/p95'], 12.5);
  for (const text of [output.split('\n').slice(1).join('\n'), output + '\n' + output,
    output.replace('0.95', 'Infinity'), output.replace('0.95', 'private'), output.replace('50', '1'),
    output.replace('12.5 us/p95', ''), output + ' 1 ns/op', output.replace('0.95', '0xFF')]) {
    assert.throws(() => readGo(text, config));
  }
  assert.throws(() => readGo(output, { ...config, database: true }));
});

test('Go 退出失败仍只归档已校验的行，完整输出也不能覆盖非零退出', t => {
  const temp = mkdtempSync(join(tmpdir(), 'gozero-raw-'));
  t.after(() => rmSync(temp, { recursive: true, force: true }));
  const report = { config: { samples: 50, database: false } };
  for (const count of [2, 4]) {
    const path = join(temp, count + '-go.txt');
    const partial = output.split('\n').slice(0, count).join('\n');
    assert.throws(() => archiveGo({ stdout: partial + '\nprivate', status: 9 }, report, path));
    assert.equal(report.exitCode, 9);
    assert.equal(readFileSync(path, 'utf8'), partial + '\n');
  }
});

test('数据库归档核实实际行数、默认 256 条审计和磁盘卷', () => {
  const config = { database: true, users: 0, departments: 0, auditRows: 0, samples: 50 };
  const image = 'sha256:' + 'a'.repeat(64);
  const db = { mysql: '9.7.4', redis: '8.10.3', mysqlImage: image, redisImage: image, storage: 'tmpfs',
    readyMs: 1, users: 0, departments: 0, auditRows: 256, beforeBytes: 1, seededBytes: 1, afterBytes: 1 };
  const row = values => 'BENCH_DB ' + JSON.stringify({ ...db, ...values });
  for (const values of [{ users: 1 }, { departments: 1 }, { auditRows: 0 }, { storage: 'volume' }]) {
    assert.throws(() => readGo(row(values), config), /样本配置/);
  }
  assert.throws(() => readGo(row() + '\n' + row(), config), /重复/);
  assert.throws(() => readGo(row({ users: 1, storage: 'volume' }), { ...config, users: 1 }), /缺少基准项/);
});

test('中位数、零基线、配置与环境不匹配以及不完整的报告', () => {
  assert.equal(aggregate([10, 5, 3, 9].map(n => ({ metrics: { n } }))).n, 7);
  const other = structuredClone(fixture);
  other.metrics.latency = other.runs[0].metrics.latency = 8;
  const result = compare(fixture, other);
  assert.equal(result.rows.latency.percent, -20);
  assert.equal(result.rows.error.percent, null);
  assert.deepEqual(compare(fixture, { ...other, environment: { cpu: 'example', gomaxprocs: 2 } }).issues, ['environment.gomaxprocs']);
  assert(!markdown(result).includes('Infinity'));
  other.environment.cpu = 'different';
  other.config.samples = 10;
  const mismatch = compare(fixture, other);
  assert.deepEqual(mismatch.issues, ['config.samples', 'environment.cpu']);
  assert.deepEqual(mismatch.rows, {});
  assert.throws(() => compare(fixture, { ...fixture, status: 'failed' }));
  assert.throws(() => compare(fixture, { ...fixture, metrics: { latency: 10 } }));
});

test('CLI 对比接受文件及目录，拒绝覆盖和错误参数', t => {
  const temp = mkdtempSync(join(tmpdir(), 'gozero-compare-'));
  t.after(() => rmSync(temp, { recursive: true, force: true }));
  const cli = join(import.meta.dirname, 'quickstart-benchmark.mjs');
  const run = (...args) => spawnSync(process.execPath, [cli, ...args],
    { cwd: temp, env: { ...process.env, GOZERO_DEV_CALLER: '' }, windowsHide: true, encoding: 'utf8' });
  writeFileSync(join(temp, 'report.json'), JSON.stringify(fixture));
  const args = ['compare', 'report.json', '.', '--out', 'new'];
  assert.equal(run(...args).status, 0);
  assert.equal(JSON.parse(readFileSync(join(temp, 'new/report.json'))).rows.latency.percent, 0);
  assert.equal(run(...args).status, 1);
  const wrapped = spawnSync(process.execPath, [cli, 'compare', 'report.json', '.', '--out', 'wrapped'],
    { cwd: join(temp, 'new'), env: { ...process.env, GOZERO_DEV_CALLER: temp }, windowsHide: true });
  assert.equal(wrapped.status, 0);
  assert.equal(JSON.parse(readFileSync(join(temp, 'wrapped/report.json'))).status, 'passed');
  for (const values of [['docker', '--concurrency', '0,1'], ['docker', '--concurrency', '4,2'], ['quick', '--samples', '1.5'],
    ['database', '--users', '-1'], ['quick', '--duration', '5'], ['docker', '--duration', '10']]) {
    assert.equal(run(...values).status, 1);
  }
});

test('持续请求统计按成功耗时取分位，分开统计 HTTP、业务、超时、解析及传输失败', async () => {
  const responses = [Response.json({ code: 200 }), new Response('private', { status: 503 }),
    Response.json({ code: 401 }), new Response('private'), new DOMException('private', 'TimeoutError'), new Error('private')];
  const rows = [];
  for (const response of responses) {
    rows.push(await readSample('http://127.0.0.1:10001', 'private', 0, async () => {
      if (response instanceof Error) throw response;
      return response;
    }));
  }
  assert(!JSON.stringify(rows).includes('private'));
  rows[0][1] = 23;
  assert.deepEqual(summarize(rows, 2000), {
    sent: 6, ok: 1, timeout: 1, http: 1, business: 1, invalidJSON: 1, transport: 1,
    sentRPS: 3, successRPS: 0.5, errorPercent: 83.333, p50Ms: 23, p95Ms: 23, p99Ms: 23,
  });
  assert.equal(summarize(rows.slice(1), 1000).p95Ms, null);
  await assert.rejects(readSample('https://example.test', 'private', 0));
});

test('持续请求排除预热、计入在途收尾，采样失败后停止发压并等待在途请求', async t => {
  const ids = ['api', 'web', 'mysql', 'redis', 'admin-rpc'];
  let now = 0, requests = 0, finished = 0;
  t.mock.method(performance, 'now', () => now);
  const run = ([command]) => ids.map(id => command === 'container' ? '/' + id + ' ' + id + ' ' + id : id + ' 2MiB / 1GiB 1%');
  const request = async () => {
    if (++requests > 4) {
      await nextTurn();
      now += 2000;
      finished++;
    }
    return Response.json({ code: 200 });
  };
  const measure = run => measureLoad(ids, 'http://127.0.0.1:10001', ['sample'], 5, { run, request });
  const load = await measure(run);
  assert.equal(load.elapsedMs, 6000);
  assert.deepEqual(load.samples.map(row => row[0]), [0, 1, 2]);
  assert.equal(load.summary.sentRPS, 0.5);
  assert(load.resources.length > 0);
  requests = finished = 0;
  await assert.rejects(measure(args => args[0] === 'stats' ? [] : run(args)), /采样不完整/);
  assert.equal(requests, 5);
  assert.equal(finished, 1);
});

test('文件及 AI 组合版分开汇总应用与完整服务，排除一次性初始化容器', async () => {
  const services = ['api', 'web', 'mysql', 'redis', 'admin-rpc', 'file-rpc', 'rustfs', 'ai-rpc'];
  const mock = ([command]) => services.map(s => {
    if (command === 'container') return '/' + s + ' ' + s + ' ' + s;
    if (command === 'image') return s + ' 50 ' + JSON.stringify([s]);
    return s + ' 2MiB / 1GiB 5.25%';
  });
  const result = await measureExtension(services, true, mock);
  assert.deepEqual(result.usage, { total: 16, app: 10 });
  assert.equal(result.sample.totalCPU, 42);
  assert.equal(result.images.appBytes, 250);
  assert.equal(result.images.totalBytes, 400);
  const setup = { start: result, files: result, ai: structuredClone(result) };
  const images = setup.ai.images.byRootFS.flatMap(group => group.images);
  images.find(img => img.id === 'api').id = 'new-api';
  assert.deepEqual(dockerSetup(setup).images, { mysql: 'mysql', redis: 'redis', rustfs: 'rustfs' });
  images.find(img => img.id === 'rustfs').id = 'new-rustfs';
  assert.throws(() => dockerSetup(setup), /镜像发生变化/);
  await assert.rejects(measureExtension(services, false, mock));
});
