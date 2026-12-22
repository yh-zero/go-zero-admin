import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const localOrigin = /^http:\/\/127\.0\.0\.1:\d+$/;
const services = ['admin-rpc', 'api', 'mysql', 'redis', 'web'];
const units = { B: 2 ** -20, KiB: 2 ** -10, MiB: 1, GiB: 1024, TiB: 1024 ** 2 };
const round = value => Number(value.toFixed(3));

async function docker(args) {
  const { stdout } = await exec('docker', args, { windowsHide: true, timeout: 30_000 });
  return stdout.trim().split(/\r?\n/);
}

const application = ['web', 'api', 'admin-rpc', 'file-rpc', 'ai-rpc'];

async function stack(ids, run, expected = services) {
  assert.equal(ids.length, expected.length);
  const rows = await run(['container', 'inspect', '--format',
    '{{.Name}} {{index .Config.Labels "com.docker.compose.service"}} {{.Image}}', ...ids]);
  const names = new Map();
  const images = new Map();
  for (const row of rows) {
    const [name, service, image] = row.split(' ');
    names.set(name.replace(/^\//, ''), service);
    if (!images.has(image)) images.set(image, []);
    images.get(image).push(service);
  }
  assert.deepEqual([...names.values()].sort(), expected, '基础版容器不完整');

  async function memory(withCPU = false) {
    const stats = await run(['stats', '--no-stream', '--format', '{{.Name}} {{.MemUsage}}' + (withCPU ? ' {{.CPUPerc}}' : ''), ...ids]);
    assert.equal(stats.length, expected.length, '容器内存采样不完整');
    const usage = {};
    const cpu = {};
    for (const row of stats) {
      const [, name, value, unit] = /^(\S+) (\d+(?:\.\d+)?)([A-Za-z]+)(?:\s|$)/.exec(row) || [];
      const mib = Number(value) * units[unit];
      assert(names.has(name) && Number.isFinite(mib) && mib > 0, '容器内存数据缺失或单位异常');
      usage[names.get(name)] = round(mib);
      if (withCPU) {
        const percent = Number(/\s([\d.]+)%$/.exec(row)?.[1]);
        assert(Number.isFinite(percent), '容器 CPU 采样缺失');
        cpu[names.get(name)] = percent;
      }
    }
    assert.deepEqual(Object.keys(usage).sort(), expected, '容器内存采样不完整');
    const sum = (values, app = false) => round(expected.reduce((n, key) =>
      n + (!app || application.includes(key) ? values[key] : 0), 0));
    if (!withCPU) return { ...usage, total: sum(usage) };
    return { usage, cpu, appMiB: sum(usage, true), totalMiB: sum(usage), appCPU: sum(cpu, true), totalCPU: sum(cpu) };
  }
  return { images, memory };
}

async function imageSizes(images, run) {
  const rows = await run(['image', 'inspect', '--format', '{{.Id}} {{.Size}} {{json .RootFS.Layers}}', ...images.keys()]);
  // 两次构建同一目标可能仅元数据不同。完整有序层序列相同才合并，取该组较大的引擎报告值。
  const groups = new Map();
  for (const row of rows) {
    const [id, size, layers] = row.split(' ');
    const bytes = Number(size);
    const sequence = JSON.parse(layers);
    assert(images.has(id) && Number.isSafeInteger(bytes) && bytes > 0 && Array.isArray(sequence) && sequence.length, '镜像数据异常');
    if (!groups.has(layers)) groups.set(layers, { bytes: 0, images: [] });
    const group = groups.get(layers);
    group.bytes = Math.max(group.bytes, bytes);
    group.images.push({ id, services: images.get(id).sort(), bytes });
    images.delete(id);
  }
  assert.equal(images.size, 0, '镜像数据不完整');
  const byRootFS = [...groups.values()];
  const appBytes = byRootFS.reduce((sum, group) => sum + Math.max(0, ...group.images
    .filter(image => image.services.some(service => application.includes(service))).map(image => image.bytes)), 0);
  return { source: 'docker image inspect .Size', byRootFS, appBytes, totalBytes: byRootFS.reduce((sum, g) => sum + g.bytes, 0) };
}

export async function measureExtension(ids, ai, run = docker) {
  const expected = [...services, 'file-rpc', 'rustfs', ...(ai ? ['ai-rpc'] : [])].sort();
  const { images, memory } = await stack(ids, run, expected);
  const sample = await memory(true);
  return { usage: { total: sample.totalMiB, app: sample.appMiB }, sample, images: await imageSizes(images, run) };
}

export async function measureStart(ids, readyMs, { run = docker, wait = delay, idleSeconds = 10 } = {}) {
  assert(Number.isSafeInteger(idleSeconds) && idleSeconds > 0 && idleSeconds <= 3600,
    'GOZERO_MEASURE_IDLE_SECONDS 必须为 1 到 3600 之间的整数');
  const { images, memory } = await stack(ids, run);
  const readyMiB = await memory();
  const idleMs = idleSeconds * 1000;
  await wait(idleMs);
  const idleMiB = await memory();
  return { readyMs, readyMiB, idleMs, idleMiB, images: await imageSizes(images, run) };
}

// 单个请求失败时，等同批操作全部结束再让调用方清理容器。
async function joinBatch(tasks) {
  const results = await Promise.allSettled(tasks);
  const failure = results.find(result => result.status === 'rejected');
  if (failure) throw failure.reason;
  return results.map(result => result.value);
}

const paths = ['/v1/sys/profile/', '/v1/sys/menu/my', '/v1/sys/notification/my?unread_count_only=true',
  '/v1/sys/user/list?page=1&page_size=20'];

export async function measureRequests(ids, origin, adminToken, { run = docker, wait = delay, request = fetch } = {}) {
  assert(localOrigin.test(origin), '测量仅支持本机演示栈');
  assert(adminToken, '管理员登录未返回凭据');
  const { memory } = await stack(ids, run);
  const headers = { authorization: 'Bearer ' + adminToken };
  async function read(path) {
    const start = performance.now();
    const response = await request(origin + path, { headers, signal: AbortSignal.timeout(5000), redirect: 'error' });
    assert.equal(response.status, 200, path + ' HTTP 状态异常');
    const body = await response.json().catch(() => null);
    assert(body?.code === 200, path + ' 业务状态异常');
    return performance.now() - start;
  }

  await joinBatch(paths.map(read));
  const afterRequestsMiB = await memory();
  const samples = 50;
  const intervalMs = 100;
  const batches = [];
  async function load() {
    for (let i = 0; i < samples; i++) {
      if (i) await wait(intervalMs);
      batches.push(await joinBatch(paths.map(read)));
    }
  }
  // 异步取样，避免 docker stats 阻塞 HTTP 计时。负载结束后才收到的样本不能代表负载期。
  async function sampleLoad() {
    await wait(1000);
    const usage = await memory();
    assert(batches.length < samples, '内存采样已超出负载期');
    return usage;
  }
  const [, loadMiB] = await joinBatch([load(), sampleLoad()]);
  const p95Ms = Object.fromEntries(paths.map((path, i) => {
    const times = batches.map(batch => batch[i]).sort((a, b) => a - b);
    return [path, round(times[Math.ceil(samples * 0.95) - 1])];
  }));
  return { afterRequestsMiB, loadMiB, samples, intervalMs, p95Ms, paths, batches };
}

export async function measureUploads(origin, headers, request = fetch) {
  assert(localOrigin.test(origin), '测量仅支持本机演示栈');
  const maxSize = 10 << 20;
  async function upload(path, bytes, data, requestHeaders) {
    const response = await request(origin + path, {
      method: 'POST', headers: requestHeaders, body: data, signal: AbortSignal.timeout(50_000), redirect: 'error',
    });
    assert.equal(response.status, 200, path + ' HTTP 状态异常');
    const body = await response.json().catch(() => null);
    if (bytes.length > maxSize) {
      // multipart 解析失败也会返回 400，须确认到达了文件大小校验。
      assert(body?.code === 400 && body.msg === '文件大小须为 1 字节至 10 MiB', '超限文件未被大小校验拒绝');
      return;
    }
    assert(body?.code === 200 && body.result?.file, path + ' 业务状态异常');
    const file = body.result.file;
    assert(file.visibility === 'private' && file.size === bytes.length, path + ' 文件可见性或大小异常');
    assert(file.sha256 === createHash('sha256').update(bytes).digest('hex'), path + ' 文件摘要不匹配');
  }
  function multipart(name, size) {
    const bytes = Buffer.alloc(size, name);
    const data = new FormData();
    data.append('file', new Blob([bytes], { type: 'text/plain' }), name + '.txt');
    data.append('scene', 'common');
    data.append('visibility', 'private');
    return upload('/v1/sys/file/upload-multipart', bytes, data, headers);
  }

  const start = performance.now();
  await joinBatch([multipart('a', maxSize), multipart('b', maxSize)]);
  const elapsed = Math.round(performance.now() - start);
  await multipart('c', maxSize + 1);
  const bytes = Buffer.alloc(maxSize, 'd');
  const data = { name: 'd.txt', content_base64: bytes.toString('base64'), scene: 'common', visibility: 'private' };
  await upload('/v1/sys/file/upload', bytes, JSON.stringify(data), { ...headers, 'content-type': 'application/json' });
  return elapsed;
}

// 每个会话保持一个未完成请求，按固定顺序轮询，计时包含解析响应和在途请求收尾。
export async function readSample(origin, token, index, request = fetch) {
  assert(localOrigin.test(origin) && token && paths[index], '仅允许本机演示接口');
  const start = performance.now();
  let outcome = 'ok';
  try {
    const response = await request(origin + paths[index], {
      headers: { authorization: 'Bearer ' + token }, signal: AbortSignal.timeout(5000), redirect: 'error',
    });
    if (response.status !== 200) {
      outcome = 'http';
      await response.body?.cancel();
    } else if ((await response.json())?.code !== 200) outcome = 'business';
  } catch (e) {
    if (e.name === 'TimeoutError' || e.name === 'AbortError') outcome = 'timeout';
    else if (e.name === 'SyntaxError') outcome = 'invalidJSON';
    else outcome = 'transport';
  }
  return [index, round(performance.now() - start), outcome];
}

export function summarize(samples, elapsedMs) {
  const counts = { ok: 0, timeout: 0, http: 0, business: 0, invalidJSON: 0, transport: 0 };
  const times = [];
  for (const [, ms, outcome] of samples) {
    counts[outcome]++;
    if (outcome === 'ok') times.push(ms);
  }
  times.sort((a, b) => a - b);
  const p = fraction => times[Math.ceil(fraction * times.length) - 1] ?? null;
  return { sent: samples.length, ...counts, sentRPS: round(samples.length * 1000 / elapsedMs),
    successRPS: round(times.length * 1000 / elapsedMs), errorPercent: round((1 - times.length / samples.length) * 100),
    p50Ms: p(.5), p95Ms: p(.95), p99Ms: p(.99) };
}

export async function measureLoad(ids, origin, tokens, seconds, { run = docker, request = fetch } = {}) {
  assert(tokens.length > 0 && tokens.length <= 8 && new Set(tokens).size === tokens.length);
  assert(Number.isInteger(seconds) && seconds >= 5 && seconds <= 120);
  const { memory } = await stack(ids, run);
  const warmup = await joinBatch(tokens.flatMap(token => paths.map((_, i) => readSample(origin, token, i, request))));
  assert(warmup.every(row => row[2] === 'ok'), '预热未通过');
  const samples = [], resources = [];
  const start = performance.now();
  const end = start + seconds * 1000;
  let stopped = false;
  async function worker(token, index) {
    while (!stopped && performance.now() < end) samples.push(await readSample(origin, token, index++ % paths.length, request));
  }
  async function monitor() {
    while (performance.now() < end) {
      const usage = await memory(true);
      const now = performance.now();
      if (now < end) resources.push({ elapsedMs: round(now - start), ...usage });
      await delay(250);
    }
  }
  const work = joinBatch(tokens.map(worker)).then(() => performance.now() - start);
  // 资源采样异常时停止继续发压，仍等在途请求结束后再清理。
  const [elapsedMs] = await joinBatch([work, monitor().finally(() => { stopped = true; })]);
  return { sessions: tokens.length, elapsedMs, paths, samples, resources, summary: summarize(samples, elapsedMs) };
}
