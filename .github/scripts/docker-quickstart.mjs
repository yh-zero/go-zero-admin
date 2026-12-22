import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { randomBytes, randomUUID } from 'node:crypto';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { checkUserModule } from './module-example.mjs';

const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_MODULE || 'playwright-core');
const project = `gozero-smoke-${randomUUID()}`;
const webPort = process.env.GOZERO_DEMO_PORT || '18080';
const origin = `http://127.0.0.1:${webPort}`;
const captchaPath = '/v1/sys/auth/captcha';
const loginPath = '/v1/sys/auth/login';

const prebuilt = process.argv.includes('--prebuilt');
const deviceExample = process.argv.includes('--device');
const moduleExample = process.argv.includes('--module-example') || deviceExample;
const measure = process.argv.includes('--measure') && await import('./quickstart-measure.mjs');
const rawPath = measure && process.env.GOZERO_BENCH_RAW;
const results = { load: [] };

async function record(name, value) {
  if (!rawPath) return;
  results[name] = value;
  await writeFile(rawPath, JSON.stringify(results) + '\n');
}

// 独立浏览器上下文沿用演示栈正常登录路径，不复用令牌，不更改限流或权限。
async function runLoad(browser, initialToken) {
  const levels = process.env.GOZERO_BENCH_LEVELS;
  if (!rawPath || !levels) return;
  assert(/^[1-8](,[1-8])*$/.test(levels));
  const tokens = [initialToken];
  for (const sessions of levels.split(',').map(Number)) {
    while (tokens.length < sessions) {
      const client = await browser.newPage({ userAgent: project + '-load-' + tokens.length, viewport: { width: 1440, height: 900 } });
      try {
        tokens.push(await checkUserList(client));
      } finally {
        await client.close();
      }
    }
    const sample = await measure.measureLoad(containerIds(), origin, tokens, Number(process.env.GOZERO_BENCH_DURATION));
    results.load.push(sample);
    await record('load', results.load);
    console.log('基础版并发会话', sessions, JSON.stringify(sample.summary));
    assert(sample.resources.length && sample.summary.ok > 0, '并发测试缺少有效样本');
  }
}

assert(!moduleExample || !prebuilt, '模块示例需要源码目录内的独立业务 SQL');
let withFiles = false;
let withAI = false;
// 只接受本轮生成的测试配置，不连开发者的上游。
const aiConfig = {
  AI_DIFY_URL: '', AI_DIFY_KEY: '', AI_RAGFLOW_URL: '', AI_RAGFLOW_KEY: '',
  AI_CONNECTION_KEY: randomBytes(32).toString('base64'), AI_ALLOWED_BASES: 'https://dify.example.test/v1',
  AI_INSTANCE_ID: randomUUID(),
};

function compose(args, override, capture = false) {
  const files = ['-f', 'compose.yaml'];
  if (withFiles) files.push('-f', 'compose.files.yaml');
  if (withAI) files.push('-f', 'compose.ai.yaml');
  if (override) files.push('-f', override);
  return execFileSync('docker', ['compose', '-p', project, ...files, ...args], {
    encoding: 'utf8', stdio: capture ? ['ignore', 'pipe', 'inherit'] : 'inherit',
    env: { ...process.env, ...aiConfig, GOZERO_DEMO_PORT: webPort, MYSQL_DATASOURCE: '' },
  });
}

function containerIds() {
  return compose(['ps', '-q'], undefined, true).trim().split(/\s+/);
}

async function writeLocalOverride(directory) {
  const original = await readFile('go-zero-admin/docker/etc/admin-rpc.yaml', 'utf8');
  const local = original.replace(/^(Captcha:\r?\n  Enabled: )true\b/m, '$1false');
  assert(local !== original, '找不到默认启用的 Captcha.Enabled');
  const config = join(directory, 'admin.yaml');
  await writeFile(config, local);
  const override = join(directory, 'compose.json');
  await writeFile(override, JSON.stringify({ services: { 'admin-rpc': { volumes: [
    { type: 'bind', source: config, target: '/app/etc/admin.yaml', read_only: true },
  ] } } }));
  return override;
}

async function checkStack(captchaEnabled) {
  // 替换 RPC 容器后，API 和反向代理可能仍在重新连接上游。
  const deadline = Date.now() + 60_000;
  for (;;) {
    try {
      for (const path of ['/ready', captchaPath]) {
        const response = await fetch(origin + path, { signal: AbortSignal.timeout(5000) });
        assert.equal(response.status, 200, `${path} HTTP 状态异常`);
        const { code, result } = await response.json();
        assert.equal(code, 200, `${path} 业务状态异常`);
        if (path === '/ready') {
          assert.equal(result.ready, true, 'API 尚未就绪');
        } else {
          assert.equal(result.enabled, captchaEnabled, '验证码开关未生效');
          assert.equal(Boolean(result.captcha_id), captchaEnabled, '验证码 ID 与开关不符');
          assert(captchaEnabled ? result.image_base64.startsWith('data:image/') : result.image_base64 === '', '验证码图片与开关不符');
        }
      }
      return;
    } catch (error) {
      if (Date.now() >= deadline) throw error;
      await delay(2000);
    }
  }
}

async function checkRequest(page, method, path, action, pageSize) {
  const [response] = await Promise.all([
    page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.origin === origin && url.pathname === path && response.request().method() === method &&
        (!pageSize || url.searchParams.get('page_size') === String(pageSize));
    }),
    action(),
  ]);
  assert.equal(response.status(), 200, `${path} HTTP 状态异常`);
  const { code, result } = await response.json();
  assert.equal(code, 200, `${path} 业务状态异常`);
  return result;
}

async function checkStaticAssets() {
  const page = await fetch(origin + '/login');
  assert.equal(page.headers.get('cache-control'), 'no-cache', '入口页应重新验证');
  const names = compose(['exec', '-T', 'web', 'ls', '-S', '/usr/share/nginx/html/assets'], undefined, true).trim().split(/\s+/);
  for (const ext of ['js', 'css', 'wasm']) {
    const file = names.find(name => name.endsWith('.' + ext));
    assert(file, `找不到 ${ext} 静态资源`);
    const response = await fetch(origin + '/assets/' + file, { headers: { 'Accept-Encoding': 'gzip' } });
    assert.equal(response.status, 200);
    assert.equal(response.headers.get('content-encoding'), 'gzip', file);
    assert.match(response.headers.get('vary') || '', /accept-encoding/i);
    assert.equal(response.headers.get('cache-control'), 'public, max-age=31536000, immutable');
    assert((await response.arrayBuffer()).byteLength > 1024);
  }
  for (const path of ['/assets/missing-12345678.js', '/mascots/missing.riv']) {
    const missing = await fetch(origin + path);
    assert.equal(missing.status, 404, path);
    assert(!/immutable/i.test(missing.headers.get('cache-control') || ''), path);
  }
  assert(!(await fetch(origin + '/ready')).headers.get('cache-control')?.includes('immutable'));
  console.log('静态资源压缩、长缓存、缺失文件和入口页回归通过');
}

async function checkFileService(page, enabled) {
  const [profile, menu, unread] = await Promise.all([
    page.waitForResponse(response => new URL(response.url()).pathname.replace(/\/$/, '') === '/v1/sys/profile'),
    page.waitForResponse(response => new URL(response.url()).pathname === '/v1/sys/menu/my'),
    page.waitForResponse(response => new URL(response.url()).pathname === '/v1/sys/notification/my'
      && new URL(response.url()).searchParams.get('unread_count_only') === 'true'),
    page.goto(origin + '/sys/profile'),
  ]);
  const { list, perm_codes: codes } = (await menu.json()).result;
  assert.equal(list.some(item => item.path === '/sys/file'), enabled);
  assert.equal(codes.includes('sys:file:upload'), enabled);
  const bell = (await unread.json()).result;
  assert.deepEqual(bell.list, []);
  assert.equal(bell.total, bell.unread_count);
  const request = await profile.request().allHeaders();
  const headers = { authorization: request.authorization };
  if (request['x-dept-id']) headers['x-dept-id'] = request['x-dept-id'];
  const legacy = await fetch(origin + '/v1/sys/menu/my/perm-codes', { headers });
  assert.deepEqual((await legacy.json()).result.codes.sort(), codes.sort());
  const csv = await fetch(origin + '/v1/sys/audit/export', {
    method: 'POST', headers: { ...headers, 'content-type': 'application/json' },
    body: JSON.stringify({ module: 'sys/auth', action: 'login' }),
  });
  assert.equal(csv.status, 200);
  assert.match(csv.headers.get('content-type') || '', /^text\/csv/);
  const text = await csv.text();
  assert.match(text, /^id,user_id,username,module,action,method,path,result,.*dept_id\r?\n/);
  assert(text.includes(',sys/auth,login,POST,/v1/sys/auth/login,'), '同步导出缺少本次登录审计');
  await page.getByRole('button', { name: '保存资料' }).waitFor();
  const upload = page.getByRole('button', { name: '上传头像' });
  if (enabled) await upload.waitFor();
  assert.equal(await upload.count(), enabled ? 1 : 0);
  if (!enabled) {
    const blocked = await fetch(origin + '/v1/sys/file/list?page=1&page_size=10', {
      headers,
    });
    const { code } = await blocked.json();
    assert.equal(blocked.status, 503, `文件列表 HTTP ${blocked.status} 业务码 ${code}`);
    assert.equal(code, 503);
    console.log('基础版隐藏文件和头像入口，授权用户访问文件接口返回 503');
    return;
  }
  // 复用已登录会话，只在浏览器内模拟只读权限快照。服务端真实权限保持不变。
  const permissionURL = origin + '/v1/sys/menu/my';
  await page.route(permissionURL, async route => {
    const response = await route.fetch();
    const body = await response.json();
    body.result.perm_codes = body.result.perm_codes.filter(code => !code.startsWith('sys:file:'));
    await route.fulfill({ response, json: body });
  });
  try {
    const [snapshot] = await Promise.all([
      page.waitForResponse(permissionURL),
      checkRequest(page, 'GET', '/v1/sys/file/list', () => page.goto(origin + '/sys/file')),
    ]);
    assert(!(await snapshot.json()).result.perm_codes.includes('sys:file:upload'));
    await page.getByRole('button', { name: '刷新文件列表' }).waitFor();
    assert.equal(await page.locator('[aria-label="上传文件可见性"], input[type="file"]').count(), 0);
    assert.equal(await page.getByRole('button', { name: '上传文件', exact: true }).count(), 0);
  } finally {
    await page.unroute(permissionURL);
  }
  console.log('文件版只读权限快照保留查询，上传入口和可见性选择器均已隐藏');
  await checkRequest(page, 'GET', '/v1/sys/file/list', () => page.goto(origin + '/sys/file'));
  await page.locator('[aria-label="上传文件可见性"]').waitFor({ state: 'attached' });
  const file = { name: 'smoke.txt', mimeType: 'text/plain', buffer: Buffer.from(project) };
  const result = await checkRequest(page, 'POST', '/v1/sys/file/upload-multipart', () =>
    page.locator('input[type="file"]').setInputFiles(file));
  assert(result.file.id > 0, '上传未返回文件 ID');
  console.log('文件版菜单、头像入口、列表和 RustFS 上传通过');
  if (measure) {
    const elapsed = await measure.measureUploads(origin, headers);
    await record('uploadMs', elapsed);
    console.log(`两个 10 MiB 文件并发上传及校验通过，共 ${elapsed} ms`);
    console.log('超限 1 字节的表单文件已拒绝，10 MiB JSON 上传及校验通过');
  }
}

async function checkAIService(token) {
  const headers = { authorization: 'Bearer ' + token };
  const menu = await fetch(origin + '/v1/sys/menu/my', { headers });
  const { list, perm_codes: codes } = (await menu.json()).result;
  assert.equal(list.some(item => item.path === '/ai/chat'), withAI);
  assert.equal(codes.includes('ai:chat:use'), withAI);
  assert.equal(codes.includes('sys:file:upload'), withFiles);
  const workspace = await fetch(origin + '/v1/sys/ai/workspace', { headers });
  const { code, result } = await workspace.json();
  assert.equal(workspace.status, withAI ? 200 : 503);
  assert.equal(code, workspace.status);
  if (!withAI) return;
  assert.deepEqual(result.list, []);
  const connections = await fetch(origin + '/v1/sys/ai/connections', { headers });
  assert.equal(connections.status, 200);
  const config = (await connections.json()).result;
  assert.equal(config.editable, true);
  assert.deepEqual(config.allowed_bases, [aiConfig.AI_ALLOWED_BASES]);
  assert.deepEqual(config.list, []);
}

async function checkUserList(page) {
  await page.goto(origin);
  await page.waitForURL(`${origin}/login`);
  await page.getByPlaceholder('请输入用户名').fill('admin');
  await page.getByPlaceholder('请输入密码').fill('Admin@123456');
  const session = await checkRequest(page, 'POST', loginPath, () => page.getByRole('button', { name: '登录工作台' }).click());
  await page.waitForURL(`${origin}/dashboard`);
  const users = await checkRequest(page, 'GET', '/v1/sys/user/list', () =>
    page.getByRole('link', { name: /用户管理.*账号与成员信息/ }).click(), 20);
  await page.waitForURL(`${origin}/sys/user`);
  assert(users.list.some(user => user.username === 'admin'), '用户列表接口未返回初始化管理员');
  await page.getByRole('table').getByRole('button', { name: 'admin', exact: true }).waitFor();
  return session.access_token;
}

async function readLoginAudit(page, adminToken) {
  // 两类记录独立排队，不能按先后顺序选第一条。只重查列表，不重复登录。
  const deadline = Date.now() + 10_000;
  do {
    let audit = await checkRequest(page, 'GET', '/v1/sys/audit/list', () => page.goto(`${origin}/sys/audit`), 20);
    if (adminToken && audit.total > audit.list.length) {
      // 模块示例产生的写入可能把原登录记录挤出首页。只读复核原会话与登录路径。
      const response = await fetch(origin + '/v1/sys/audit/list?username=admin&path=' + encodeURIComponent(loginPath), {
        headers: { authorization: 'Bearer ' + adminToken }, signal: AbortSignal.timeout(5000),
      });
      assert.equal(response.status, 200);
      const body = await response.json();
      assert.equal(body.code, 200);
      audit = body.result;
    }
    const rows = audit.list.filter(row => row.user_agent === project && row.path === loginPath &&
      row.username === 'admin' && row.result === 1 && row.id > 0 && row.created_at > 0);
    const record = rows.find(row => row.module === 'sys/auth' && row.action === 'login');
    const security = rows.find(row => row.module === 'security' && row.action === 'login_success');
    if (record && security) {
      return { id: record.id, createdAt: record.created_at, securityId: security.id, securityAt: security.created_at };
    }
    await delay(250);
  } while (Date.now() < deadline);
  assert.fail('未同时找到本轮登录的操作审计和安全事件');
}

const directory = await mkdtemp(join(tmpdir(), 'gozero-docker-smoke-'));
let browser;
let started = false;
try {
  const override = await writeLocalOverride(directory);
  console.log(`本轮 Compose 项目 ${project}，入口 ${origin}`);
  browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_BROWSER_PATH || undefined });
  const page = await browser.newPage({ userAgent: project, viewport: { width: 1440, height: 900 } });
  started = true;
  const build = prebuilt ? '--no-build' : '--build';
  if (measure && !prebuilt) compose(['build']);
  const start = performance.now();
  compose(['up', '-d', measure ? '--no-build' : build, '--wait']);
  if (measure) {
    const readyMs = Math.round(performance.now() - start);
    const idleSeconds = Number(process.env.GOZERO_MEASURE_IDLE_SECONDS ?? 10);
    const startSample = await measure.measureStart(containerIds(), readyMs, { idleSeconds });
    console.log('基础版空卷启动测量', JSON.stringify(startSample));
    await record('start', startSample);
    if (rawPath) {
      // 一并核对后续扩展测量的内存参数，只保留白名单中的配置。
      const { services } = JSON.parse(compose(['-f', 'compose.files.yaml', '-f', 'compose.ai.yaml',
        'config', '--format', 'json'], undefined, true));
      const settings = {};
      for (const service of ['api', 'admin-rpc', 'file-rpc', 'ai-rpc']) {
        for (const [key, value] of Object.entries(services[service].environment)) {
          if (['GOMEMLIMIT', 'GOZERO_SESSION_REDIS_MAX_IDLE_CONNS', 'GOZERO_MYSQL_MAX_OPEN_CONNS', 'GOZERO_MYSQL_MAX_IDLE_CONNS'].includes(key)) {
            assert(/^\d+(?:[KMG]i?B)?$/i.test(value));
            settings[service + '.' + key] = value;
          }
        }
        assert(settings[service + '.GOMEMLIMIT'], '缺少服务内存配置');
      }
      const buffer = services.mysql.command.find(arg => arg.startsWith('--innodb-buffer-pool-size='));
      assert(/^--innodb-buffer-pool-size=\d+[KMG]?$/i.test(buffer));
      await record('settings', { ...settings, buffer });
    }
  }
  compose(['exec', '-T', 'api', 'sh', '-ec', 'test -x /app/api && test -x /app/admin-rpc && test ! -e /app/file-rpc && test ! -e /app/ai-rpc']);
  assert.equal(compose(['ps', '--services', '--status', 'running'], undefined, true).trim().split(/\s+/).length, 5);
  const nginx = compose(['exec', '-T', 'web', 'nginx', '-T'], undefined, true);
  assert.match(nginx, /^\s*worker_processes\s+4;/m);
  assert.match(nginx, /^\s*worker_connections\s+4096;/m);
  compose(['exec', '-T', 'web', 'sh', '-ec', 'test "$(ulimit -n)" -gt 4096']);
  await checkStaticAssets();
  compose(['--profile', 'migrate', 'run', '--rm', '--no-deps', ...(prebuilt ? [] : ['--build']), 'migrate', 'status']);
  compose(['--profile', 'migrate', 'run', '--rm', '--no-deps', 'migrate', 'up']);
  if (moduleExample) {
    const sql = join(process.cwd(), 'go-zero-admin/data/db/business', deviceExample ? '' : 'examples/device');
    const business = ['--profile', 'migrate', 'run', '--rm', '--no-deps', '-v', sql + ':/app/data/db/business:ro', 'migrate', '-business'];
    compose([...business, 'up']);
    // 同一条 CREATE TABLE 再次执行会失败。第二次必须由独立业务版本表跳过。
    compose([...business, 'up']);
    compose(['--profile', 'migrate', 'run', '--rm', '--no-deps', 'migrate', 'audit']);
  }
  await checkStack(true);
  await page.goto(`${origin}/login`);
  await page.getByRole('img', { name: '登录验证码' }).waitFor();
  await page.goto('about:blank');
  console.log('空卷启动成功，登录页显示默认图形验证码');
  compose(['up', '-d', '--no-deps', '--wait', 'admin-rpc'], override);
  await checkStack(false);
  const adminToken = await checkUserList(page);
  if (measure) {
    // 暂停页面轮询。验证码覆盖已重建 admin-rpc，须重新获取当前容器。
    await page.goto('about:blank');
    const light = await measure.measureRequests(containerIds(), origin, adminToken);
    const { batches, ...summary } = light;
    console.log('基础版登录后测量', JSON.stringify(summary));
    await record('light', light);
    await runLoad(browser, adminToken);
  }
  const audit = await readLoginAudit(page);
  await checkFileService(page, false);
  await checkAIService(adminToken);
  if (moduleExample) {
    const device = deviceExample && await import('./check-device.mjs');
    await checkUserModule(origin, adminToken, page, device && device.checkDevice);
  }
  console.log(`真实登录与用户列表通过，已生成审计记录 ${audit.id}`);

  await page.goto('about:blank');
  compose(['down']);
  withFiles = true;
  compose(['up', '-d', build, '--wait']);
  compose(['exec', '-T', 'file-rpc', 'sh', '-ec', 'test -x /app/file-rpc && test ! -e /app/api && test ! -e /app/admin-rpc']);
  await checkStack(true);
  await checkFileService(page, true);
  if (rawPath) await record('files', await measure.measureExtension(containerIds(), false));
  await page.goto('about:blank');
  withAI = true;
  compose(['up', '-d', build, '--wait', 'api', 'ai-rpc']);
  compose(['exec', '-T', 'ai-rpc', 'sh', '-ec', 'test -x /app/ai-rpc && test ! -e /app/api && test ! -e /app/file-rpc']);
  await checkStack(true);
  await checkAIService(adminToken);
  if (rawPath) await record('ai', await measure.measureExtension(containerIds(), true));
  console.log('基础版关闭 AI，组合版文件权限与 AI 工作台同时可用');
  assert.deepEqual(await readLoginAudit(page, adminToken), audit, '重启后未找到同一条登录审计记录');
  await checkRequest(page, 'POST', '/v1/sys/auth/logout', () => page.getByRole('button', { name: '退出登录' }).click());
  await page.waitForURL(`${origin}/login`);
  console.log('保留卷重启后验证码已恢复，原会话可读取同一条审计记录，登出成功');
} finally {
  try {
    if (started) compose(['down', '--volumes', '--remove-orphans', ...(prebuilt ? [] : ['--rmi', 'local'])]);
  } finally {
    try {
      await browser?.close();
    } finally {
      await rm(directory, { recursive: true, force: true });
    }
  }
}
