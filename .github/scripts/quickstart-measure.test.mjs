import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import test from 'node:test';
import { setImmediate as nextTurn } from 'node:timers/promises';
import { measureRequests, measureStart, measureUploads } from './quickstart-measure.mjs';

const services = ['mysql', 'web', 'admin-rpc', 'api', 'redis'];
const ids = services.map((_, i) => 'container-' + i);
const origin = 'http://127.0.0.1:18080';
const wait = async () => {};

function fixture({ sameID = false, usage = ['1GiB', '512KiB', '17.25MiB', '8MiB', '1048576B'] } = {}) {
  return ([command, ...args]) => {
    if (command === 'image') {
      const keys = args.slice(3);
      assert.equal(keys.length, sameID ? 4 : 5);
      return keys.map(key => {
        const layers = ['api', 'admin-rpc'].includes(key) ? ['base', 'core'] : ['base', key];
        return key + ' ' + (key === 'api' ? 106 : 100) + ' ' + JSON.stringify(layers);
      });
    }
    assert.deepEqual(args.slice(-5), ids);
    if (command === 'container') return services.map(name =>
      `/test-${name}-1 ${name} ${sameID && name === 'api' ? 'admin-rpc' : name}`);
    assert.equal(command, 'stats');
    return usage.map((value, i) => `test-${services[i]}-1 ${value} / 16GiB`).reverse();
  };
}

test('按服务匹配打乱的内存样本，完整层相同的不同镜像取较大字节数', async () => {
  const start = await measureStart(ids, 321, { run: fixture(), wait: ms => assert.equal(ms, 10_000) });
  assert.equal(start.readyMs, 321);
  assert.deepEqual(start.readyMiB, { mysql: 1024, web: 0.5, 'admin-rpc': 17.25, api: 8, redis: 1, total: 1050.75 });
  assert.deepEqual(start.idleMiB, start.readyMiB);
  assert.equal(start.images.totalBytes, 406);
  const core = start.images.byRootFS.find(group => group.images.length === 2);
  assert.deepEqual(core.images.map(image => image.bytes), [100, 106]);
  const shared = await measureStart(ids, 300, { run: fixture({ sameID: true }), wait });
  assert.equal(shared.images.totalBytes, 400);
  assert.deepEqual(shared.images.byRootFS.find(g => g.images[0].services.length === 2).images[0].services,
    ['admin-rpc', 'api']);
});

test('支持 30 分钟空闲对比，拒绝无效采样间隔', async () => {
  const start = await measureStart(ids, 100, {
    run: fixture(), idleSeconds: 1800, wait: ms => assert.equal(ms, 1_800_000),
  });
  assert.equal(start.idleMs, 1_800_000);
  for (const idleSeconds of [0, -1, 1.5, NaN, 3601]) {
    await assert.rejects(measureStart(ids, 100, { run: fixture(), wait, idleSeconds }), /GOZERO_MEASURE_IDLE_SECONDS/);
  }
});

test('容器缺失、未知单位和无效读数不计入总量', async () => {
  for (const usage of [['1MiB'], services.map(() => '2MB'), services.map(() => '0B')]) {
    await assert.rejects(measureStart(ids, 100, { run: fixture({ usage }), wait }), /容器内存/);
  }
});

test('四个接口各预热一次后采样 50 次，P95 取第 48 个有序耗时', async t => {
  let now = 0;
  t.mock.method(performance, 'now', () => now);
  const counts = new Map();
  const request = async (url, { headers }) => {
    assert.equal(headers.authorization, 'Bearer sample');
    const previous = counts.get(url) || 0;
    counts.set(url, previous + 1);
    return { status: 200, json: async () => {
      if (url.endsWith('/profile/')) now += previous ? 51 - previous : 999;
      return { code: 200 };
    } };
  };
  const result = await measureRequests(ids, origin, 'sample', { run: fixture(), request, wait });
  assert.deepEqual([...counts.values()], [51, 51, 51, 51]);
  assert.deepEqual(Object.values(result.p95Ms), [48, 48, 48, 48]);
  assert.equal(result.afterRequestsMiB.total, 1050.75);
  assert.equal(result.loadMiB.total, 1050.75);
  assert(!JSON.stringify(result).includes('Bearer'));
});

test('负载结束后返回的内存读数不能当作负载期间采样', async () => {
  const request = async () => ({ status: 200, json: async () => ({ code: 200 }) });
  const late = ms => ms === 1000 ? new Promise(resolve => setImmediate(resolve)) : undefined;
  await assert.rejects(measureRequests(ids, origin, 'sample', { run: fixture(), request, wait: late }), /超出负载期/);
});

test('拒绝非本机目标和 HTTP 或业务失败，不输出响应原文', async () => {
  const options = { run: fixture(), wait };
  await assert.rejects(measureRequests(ids, 'https://example.test', 'sample', options));
  for (const response of [new Response('private', { status: 503 }), Response.json({ code: 401 }), new Response('private')]) {
    const request = async () => response.clone();
    await assert.rejects(measureRequests(ids, origin, 'sample', { ...options, request }),
      error => /状态异常/.test(error.message) && !/private|sample/.test(error.message));
  }
});

test('预热失败也应等待同批请求结束再拆除演示栈', async () => {
  let completed = 0;
  const request = async url => {
    if (url.endsWith('/profile/')) return new Response('', { status: 503 });
    await nextTurn();
    completed++;
    return Response.json({ code: 200 });
  };
  await assert.rejects(measureRequests(ids, origin, 'sample', { run: fixture(), request, wait }), /HTTP 状态异常/);
  assert.equal(completed, 3);
});

test('表单和 JSON 均发送 10 MiB 私有文件，超限一字节不能用解析失败代替大小校验', async () => {
  const max = 10 << 20;
  let message = '文件大小须为 1 字节至 10 MiB';
  const sizes = [];
  const request = async (url, { body, headers }) => {
    let bytes, visibility;
    if (url === origin + '/v1/sys/file/upload') {
      assert.equal(headers['content-type'], 'application/json');
      const data = JSON.parse(body);
      bytes = Buffer.from(data.content_base64, 'base64');
      visibility = data.visibility;
      sizes.push(bytes.length);
    } else {
      assert.equal(url, origin + '/v1/sys/file/upload-multipart');
      const file = body.get('file');
      sizes.push(file.size);
      if (file.size > max) return Response.json({ code: 400, msg: message });
      bytes = await file.bytes();
      visibility = body.get('visibility');
    }
    const sha256 = createHash('sha256').update(bytes).digest('hex');
    return Response.json({ code: 200, result: { file: { size: bytes.length, sha256, visibility } } });
  };
  assert(await measureUploads(origin, {}, request) >= 0);
  assert.deepEqual(sizes, [max, max, max + 1, max]);
  message = 'multipart 表单不合法';
  await assert.rejects(measureUploads(origin, {}, request), /大小校验/);
});
