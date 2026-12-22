import assert from 'node:assert/strict';
import { isDeepStrictEqual } from 'node:util';

const required = [
  'AdminAuthorization/Load64', 'AdminAuthorization/AllowLast', 'AdminAuthorization/DenyOtherDept', 'AdminHTTPPing',
];
const database = [
  'AdminReads/AccessContext', 'AdminReads/MyMenus', 'AdminReads/DeptTree', 'AdminReads/UserPage20',
  'AdminStorage/ScopedUserDetail', 'AdminStorage/UserCacheHit', 'AdminStorage/AuditInsert', 'AdminStorage/AuditExport',
  'AdminStorage/AuditExportModuleOnly', 'AdminSessionMiss', 'AdminLogin', 'AuditCSVExport',
];

function requiredUnits(name) {
  const units = new Set(['ns/op', 'B/op', 'allocs/op']);
  if (!name.startsWith('AdminAuthorization/') && name !== 'AuditCSVExport') units.add('us/p95');
  if (name.startsWith('AdminReads/') || name === 'AdminStorage/UserCacheHit') units.add('SQL/op');
  if (name.startsWith('AdminReads/') || name.startsWith('AdminStorage/AuditExport')) units.add('rows/op');
  if (name === 'AdminSessionMiss') units.add('Redis/op');
  if (name === 'AdminLogin') units.add('workers');
  return units;
}

// 按基准名和单位筛选，禁止直接归档子进程日志、错误正文或环境变量。
export function readGo(output, config, lines = []) {
  const metrics = {};
  const expected = new Set(config.database ? [...required, ...database] : required);
  let db;
  let gomaxprocs;
  for (const line of output.split(/\r?\n/)) {
    if (line.startsWith('BENCH_DB ')) {
      assert(config.database && !db, '数据库测量信息重复或不适用');
      db = JSON.parse(line.slice(9));
      const scaled = config.users || config.departments || config.auditRows;
      assert(db.storage === (scaled ? 'volume' : 'tmpfs') && db.users === config.users &&
        db.departments === config.departments && db.auditRows === (config.auditRows || 256), '数据库测量与样本配置不符');
      for (const key of ['mysql', 'redis']) {
        assert.match(db[key], /^\d+\.\d+\.\d+$/);
        assert.match(db[key + 'Image'], /^sha256:[\da-f]{64}$/);
      }
      for (const key of ['readyMs', 'users', 'departments', 'auditRows', 'beforeBytes', 'seededBytes', 'afterBytes']) {
        assert(Number.isSafeInteger(db[key]) && db[key] >= 0);
      }
      assert.equal(Object.keys(db).length, 12);
      lines.push('BENCH_DB ' + JSON.stringify(db));
      continue;
    }
    const match = /^Benchmark([\w/]+)(?:-(\d+))?\s+(\d+)\s+(.+)$/.exec(line);
    if (!match) continue;
    const [, name, parallelism = '1', count, data] = match;
    // Go 在基准名后追加实际 GOMAXPROCS，单线程时省略后缀。
    gomaxprocs ??= Number(parallelism);
    assert(Number.isSafeInteger(gomaxprocs) && gomaxprocs > 0 && gomaxprocs === Number(parallelism),
      '同一轮的 Go 并行度不一致');
    assert(expected.delete(name) && Number(count) === config.samples, '基准项重复、未知或样本不足');
    const fields = data.trim().split(/\s+/);
    const units = requiredUnits(name);
    for (let i = 0; i < fields.length; i += 2) {
      const unit = fields[i + 1];
      assert(units.delete(unit), '基准单位重复或未知');
      const value = Number(fields[i]);
      assert(/^\d+(?:\.\d+)?(?:e[+-]?\d+)?$/i.test(fields[i]) && Number.isFinite(value));
      metrics[name + ' ' + unit] = value;
    }
    assert.equal(units.size, 0, '基准指标不完整');
    lines.push(line);
  }
  assert.equal(expected.size, 0, '缺少基准项，检查是否跳过或执行失败');
  assert.equal(Boolean(db), config.database, '数据库测量信息不完整');
  if (db) {
    for (const key of ['readyMs', 'beforeBytes', 'seededBytes', 'afterBytes']) metrics['DB ' + key] = db[key];
  }
  return { lines, metrics, db, gomaxprocs };
}

// 应用镜像随版本变化。数据服务在各阶段应保持同一镜像，跨轮次和版本也要核实。
export function dockerSetup(data) {
  const images = {};
  for (const stage of [data.start, data.files, data.ai]) {
    for (const image of stage.images.byRootFS.flatMap(group => group.images)) {
      for (const service of image.services) {
        if (!['mysql', 'redis', 'rustfs'].includes(service)) continue;
        images[service] ??= image.id;
        assert.equal(images[service], image.id, '测量期间数据服务镜像发生变化');
      }
    }
  }
  assert(images.mysql && images.redis && images.rustfs, '数据服务镜像不完整');
  return { images, settings: data.settings };
}

export function dockerMetrics(data) {
  const metrics = { '基础版就绪 ms': data.start.readyMs };
  const stages = { 就绪: data.start.readyMiB, 空闲: data.start.idleMiB,
    预热: data.light.afterRequestsMiB, 轻载: data.light.loadMiB };
  for (const [name, usage] of Object.entries(stages)) {
    metrics[name + ' 整栈 MiB'] = usage.total;
    metrics[name + ' 应用 MiB'] = Number((usage.api + usage['admin-rpc'] + usage.web).toFixed(3));
  }
  for (const [path, ms] of Object.entries(data.light.p95Ms)) metrics['轻载 P95 ms ' + path] = ms;
  for (const [name, stage] of Object.entries({ 基础版: data.start, 文件版: data.files, 文件及AI版: data.ai })) {
    metrics[name + ' 镜像 B'] = stage.images.totalBytes;
    metrics[name + ' 应用镜像 B'] = stage.images.appBytes;
    if (stage.usage) {
      metrics[name + ' 整栈 MiB'] = stage.usage.total;
      metrics[name + ' 应用 MiB'] = stage.usage.app;
    }
  }
  metrics['文件版并发上传并校验 ms'] = data.uploadMs;
  for (const stage of data.load || []) {
    const prefix = '并发 ' + stage.sessions + ' ';
    for (const [key, value] of Object.entries(stage.summary)) metrics[prefix + key] = value;
    for (const key of ['appMiB', 'totalMiB', 'appCPU', 'totalCPU']) {
      metrics[prefix + '采样最大 ' + key] = Math.max(...stage.resources.map(row => row[key]));
    }
  }
  assert(Object.values(metrics).every(n => Number.isFinite(n) && n >= 0), 'Docker 采样不足');
  return metrics;
}

export function aggregate(runs) {
  const metrics = {};
  const keys = Object.keys(runs[0].metrics).sort();
  assert(keys.length > 0);
  for (const run of runs) assert.deepEqual(Object.keys(run.metrics).sort(), keys);
  for (const key of keys) {
    const values = runs.map(run => run.metrics[key]).sort((a, b) => a - b);
    assert(values.every(n => Number.isFinite(n) && n >= 0));
    metrics[key] = (values[Math.floor((values.length - 1) / 2)] + values[Math.floor(values.length / 2)]) / 2;
  }
  return metrics;
}

export function compare(before, after) {
  const issues = [];
  for (const report of [before, after]) {
    assert(report.schema === 1 && report.kind === 'measurement' && report.status === 'passed', '仅能对比完整成功的测量报告');
    assert(report.config?.runs === report.runs?.length && report.runs.length > 0 && report.environment?.cpu);
    assert(isDeepStrictEqual(aggregate(report.runs), report.metrics), '报告汇总与各轮记录不一致');
  }
  for (const section of ['config', 'environment']) {
    for (const key of new Set([...Object.keys(before[section]), ...Object.keys(after[section])])) {
      if (!isDeepStrictEqual(before[section][key], after[section][key])) issues.push(section + '.' + key);
    }
  }
  if (!isDeepStrictEqual(Object.keys(before.metrics).sort(), Object.keys(after.metrics).sort())) issues.push('metrics');
  const rows = {};
  if (!issues.length) {
    for (const [key, base] of Object.entries(before.metrics)) {
      const candidate = after.metrics[key];
      rows[key] = { base, candidate, percent: base === 0 ? null : Number(((candidate / base - 1) * 100).toFixed(2)) };
    }
  }
  return { schema: 1, kind: 'comparison', status: issues.length ? 'incompatible' : 'passed', issues, rows,
    baseline: before.source, candidate: after.source };
}

export function markdown(report) {
  const comparison = report.kind === 'comparison';
  const md = ['# ' + (comparison ? '性能对比' : '性能实测'), '', '状态 ' + report.status, ''];
  if (comparison) {
    md.push('基线 ' + report.baseline.commit + '，候选 ' + report.candidate.commit, '');
    if (report.issues.length) return [...md, '无法比较，条件不同的字段为 ' + report.issues.join('、'), ''].join('\n');
    md.push('变化率为候选值相对基线的变化。基线为零时不计算百分比。', '',
      '| 指标 | 基线 | 候选 | 变化 |', '| --- | ---: | ---: | ---: |');
    for (const [key, row] of Object.entries(report.rows)) {
      md.push(`| ${key} | ${row.base} | ${row.candidate} | ${row.percent == null ? '—' : row.percent + '%'} |`);
    }
  } else {
    md.push('提交 ' + report.source.commit + (report.source.dirty ? '（工作区有改动）' : '') + '，采集时间 ' + report.started,
      '', '执行参数与环境', '', '```json', JSON.stringify({ ...report.config, ...report.environment }, null, 2), '```', '',
      '详见 [逐轮结果](report.json) 和 [白名单原始记录](raw/)。', '');
    if (report.failure) md.push('失败阶段 ' + report.failure, '');
    if (report.metrics) {
      md.push('以下为每项各轮中位数。Go ns/op 按总墙钟时间均摊，登录 P95 使用单请求延迟。', '',
        '轻载为四接口并发 50 轮。持续并发的 RPS 包含收尾时间，分位数仅用成功请求。内存和 CPU 为采样值，镜像字节来自 Docker 引擎。单机结果不代表生产容量。', '',
        '| 指标 | 中位数 | ' + report.runs.map((_, i) => '第 ' + (i + 1) + ' 轮').join(' | ') + ' |',
        '| --- | ---: |' + ' ---: |'.repeat(report.runs.length));
      for (const [key, n] of Object.entries(report.metrics)) {
        md.push(`| ${key} | ${n} | ${report.runs.map(r => r.metrics[key]).join(' | ')} |`);
      }
    }
  }
  return [...md, ''].join('\n');
}
