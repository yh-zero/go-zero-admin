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

async function stack(ids, run) {
  assert.equal(ids.length, services.length);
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
  assert.deepEqual([...names.values()].sort(), services, '基础版容器不完整');

  async function memory() {
    const stats = await run(['stats', '--no-stream', '--format', '{{.Name}} {{.MemUsage}}', ...ids]);
    assert.equal(stats.length, services.length, '容器内存采样不完整');
    const usage = {};
    for (const row of stats) {
      const [, name, value, unit] = /^(\S+) (\d+(?:\.\d+)?)([A-Za-z]+)(?:\s|$)/.exec(row) || [];
      const mib = Number(value) * units[unit];
      assert(names.has(name) && Number.isFinite(mib) && mib > 0, '容器内存数据缺失或单位异常');
      usage[names.get(name)] = round(mib);
    }
    assert.deepEqual(Object.keys(usage).sort(), services, '容器内存采样不完整');
    return { ...usage, total: round(Object.values(usage).reduce((sum, n) => sum + n, 0)) };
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
  return { source: 'docker image inspect .Size', byRootFS, totalBytes: byRootFS.reduce((sum, g) => sum + g.bytes, 0) };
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

export async function measureRequests(ids, origin, adminToken, { run = docker, wait = delay, request = fetch } = {}) {
  assert(localOrigin.test(origin), '测量仅支持本机演示栈');
  assert(adminToken, '管理员登录未返回凭据');
  const { memory } = await stack(ids, run);
  const paths = ['/v1/sys/profile/', '/v1/sys/menu/my', '/v1/sys/notification/my?unread_count_only=true',
    '/v1/sys/user/list?page=1&page_size=20'];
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
  return { afterRequestsMiB, loadMiB, samples, intervalMs, p95Ms };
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
