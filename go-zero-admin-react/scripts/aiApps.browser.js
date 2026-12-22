// 本地 Vite 页面执行 playwright-cli run-code --filename，仅使用独立浏览器上下文和接口样本。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext({ viewport: { width: 1560, height: 980 } });
  const tab = await context.newPage();
  const failures = [], writes = [], lookups = [], filters = [];
  const check = (ok, reason) => { if (!ok) throw new Error(reason); };
  tab.setDefaultTimeout(12000);
  tab.on('pageerror', error => failures.push(error.message));
  tab.on('console', event => {
    if (['warning', 'error'].includes(event.type()) && /Warning: \[antd: Tag\]|Cannot update a component|Maximum update depth exceeded/.test(event.text())) {
      failures.push('AI 工作台出现标签弃用或 React 更新警告');
    }
  });
  const menus = [
    [1, 'AI 应用', 'ai', '/ai', 'robot'], [2, 'AI 工作台', 'ai_chat', '/ai/chat', 'message'],
    [3, '应用管理', 'ai_apps', '/ai/apps', 'appstore'], [4, '调用记录', 'ai_calls', '/ai/calls', 'history'],
  ].map(([id, title, name, path, icon]) => ({ id, title, name, path, icon, type: id === 1 ? 1 : 2,
    component: name, status: 1, visible: true, parent_id: id === 1 ? 0 : 1, sort: id, api_ids: [] }));
  const permissions = ['ai:chat:use', 'ai:app:list', 'ai:app:grant', 'ai:app:test', 'ai:app:delete', 'ai:app:save', 'ai:call:list'];
  const app = { id: 15, version: 2, name: '企业知识助手', platform: 'dify', connection_name: 'company', external_id: '',
    kind: 'chat', enabled: true, role_ids: [2] };
  const apps = [app, { ...app, id: 16, name: '产品资料助手', platform: 'ragflow', connection_name: 'product', external_id: 'product_1' }];
  const thread = { id: 31, app_id: 15, app_version: 2, title: '出差报销流程', updated_at: 1710033200 };
  const message = { id: 1, request_id: '33000000-0000-4000-8000-000000000002', thread_id: 31, question: '出差后如何报销？',
    answer: '请在出差结束后 **7 个工作日内** 报销。\n1. **准备材料** 整理发票。\n2. **提交审核** 提交申请。 [1]', sources: [{ title: '报销办法.pdf', content: '报销办法摘录' }],
    status: 'succeeded', tokens: null, created_at: 1710033200 };
  const entries = [message];
  const calls = [{ id: 22, request_id: message.request_id, thread_id: 31, app_id: 15, app_name: app.name,
    platform: 'dify', username: '张明', dept_name: '销售部', status: 'timeout', latency_ms: 30000, tokens: null,
    error_code: 'TIMEOUT', created_at: message.created_at }];
  let limited = false, superAdmin = true, connectionFail = true, releaseStream, missingId;
  try {
    await context.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ version: 0, state: {
      token: 'fixture-access', refreshToken: 'fixture-refresh', sessionId: 'fixture-session',
      expiresAt: Date.now() / 1000 + 3600, refreshExpiresAt: Date.now() / 1000 + 7200,
    } })));
    await context.route('**/*', route => {
      const request = route.request(), url = new URL(request.url()), path = url.pathname;
      if (url.origin !== origin) return route.abort();
      if (!path.startsWith('/v1/')) return route.continue();
      const send = (result, code = 200, msg = '') => route.fulfill({ json: { code, msg, result } });
      if (request.method() === 'GET') {
        switch (path) {
          case '/v1/sys/dept/my': return send({ list: [{ id: 5, name: '销售部' }] });
          case '/v1/sys/menu/my': return send({ list: menus, perm_codes: limited ? ['ai:app:list'] : permissions });
          case '/v1/sys/profile/': return send({ user: { id: 6, username: '示例用户', is_super_admin: superAdmin } });
          case '/v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
          case '/v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
          case '/v1/sys/ai/workspace': return send({ list: apps });
          case '/v1/sys/ai/threads': return send({ list: [thread], total: 1 });
          case '/v1/sys/ai/threads/31': return send({ thread, list: entries, total: entries.length });
          case '/v1/sys/ai/apps': return send({ list: apps, total: apps.length });
          case '/v1/sys/ai/options': return send({ roles: [{ id: 2, name: '销售人员' }], connections: [
            { name: 'company', platform: 'dify' }, { name: 'product', platform: 'ragflow' },
          ] });
          case '/v1/sys/ai/calls':
            filters.push(url.searchParams);
            return send({ list: calls, total: 1, summary: { succeeded: 0, avg_latency_ms: 30000, tokens: 0, unknown_tokens: 1 },
              apps, departments: [{ id: 5, name: '销售部' }] });
        }
        if (path.startsWith('/v1/sys/ai/requests/')) {
          lookups.push(path.split('/').pop());
          if (lookups.at(-1) === missingId) return send({}, 404, '暂未查到该请求');
          return send({ message: entries.at(-1) });
        }
      } else {
        const body = request.postDataJSON();
        writes.push({ path, body, method: request.method(), version: url.searchParams.get('version') });
        if (path === '/v1/sys/ai/messages/stream') {
          if (body.question === '未收到回执') {
            missingId = body.request_id;
            return route.abort();
          }
          if (body.question === '取消这次请求') {
            entries.push({ ...message, id: entries.length + 1, request_id: body.request_id, question: body.question,
              answer: '', sources: [], status: 'cancelled' });
            return new Promise(resolve => { releaseStream = () => resolve(route.abort().catch(() => undefined)); });
          }
          const entry = { ...message, id: entries.length + 1, request_id: body.request_id, question: body.question,
            answer: entries.length === 1 ? '正常保存的回答' : '断流后重查的回答' };
          entries.push(entry);
          const frame = (event, data) => 'event: ' + event + '\ndata: ' + JSON.stringify(data) + '\n\n';
          return route.fulfill({ contentType: 'text/event-stream', body:
            frame('meta', { thread_id: thread.id, request_id: body.request_id }) + frame('delta', { text: '临时片段' }) +
            (entries.length === 2 ? frame('done', { message: entry }) : '') });
        }
        if (path === '/v1/sys/ai/apps/15/test') {
          if (connectionFail) { connectionFail = false; return send({}, 503, '连接不可用'); }
          return send({});
        }
        if (path === '/v1/sys/ai/apps/15/roles') { app.role_ids = body.role_ids; app.version++; return send({}); }
        if (path === '/v1/sys/ai/apps/15') {
          if (request.method() === 'DELETE') apps.shift();
          else Object.assign(app, body, { version: app.version + 1 });
          return send({ id: 15 });
        }
        if (path === '/v1/sys/ai/apps') { apps.push({ ...body, version: 1, id: 17, platform: 'dify', role_ids: [] }); return send({ id: 17 }); }
      }
      failures.push(path);
      return send({}, 400, '未登记接口');
    });
    const text = value => tab.getByText(value, { exact: true }).first();
    const button = name => tab.getByRole('button', { name, exact: true }).first();
    const row = () => tab.getByRole('row').filter({ hasText: app.name }).first();
    await tab.goto(origin + '/ai/chat');
    await text(thread.title).click();
    await text('准备材料').waitFor();
    await text('报销办法.pdf').click();
    await text('报销办法摘录').waitFor();
    await tab.keyboard.press('Escape');
    const ask = tab.locator('textarea:visible').first();
    await ask.fill('当前会话的草稿');
    await text(thread.title).click();
    check(await ask.inputValue() === '当前会话的草稿', '重复选择同一会话不能丢草稿');
    await text('产品资料助手').click();
    check(!await ask.inputValue(), '其他助手不能带入原会话草稿');
    await ask.fill('另一个助手的草稿');
    await text(thread.title).click();
    await text('准备材料').waitFor();
    check(await ask.inputValue() === '当前会话的草稿', '切回会话应恢复原草稿');
    for (const [question, answer] of [['第一问', '正常保存的回答'], ['第二问', '断流后重查的回答']]) {
      await ask.fill(question);
      await ask.press('Enter');
      await text(answer).waitFor();
    }
    check(writes.length === 2 && lookups.length === 1 && lookups[0] === writes[1].body.request_id, '断流应按原标识只查询，不重发');
    check(writes.every(w => w.body.app_version === app.version), '必须携带发起时工作台所见的应用版本');
    const sent = tab.waitForRequest(request => request.url().endsWith('/ai/messages/stream'));
    await ask.fill('取消这次请求');
    await ask.press('Enter');
    await sent;
    await button('停止生成').click();
    await text('已取消').waitFor();
    releaseStream();
    check(writes.length === 3 && lookups.length === 2 && writes[2].body.request_id === lookups[1], '取消只重查原请求');
    await button('全屏').click();
    await button('退出全屏').click();
    await text('新建对话').click();
    await text('今天想了解什么？').waitFor();
    await ask.fill('未收到回执');
    await ask.press('Enter');
    await text('取回问题').waitFor();
    await text('重查结果').click();
    await text('取回问题').click();
    check(await ask.inputValue() === '未收到回执' && await ask.isEnabled(), '未查到请求时应允许手动取回原问题');
    check(writes.length === 4 && lookups.length === 4 && lookups.slice(-2).every(id => id === missingId), '重查和取回不能提交新请求');
    await tab.setViewportSize({ width: 390, height: 844 });
    await button('我的对话').click();
    await text('产品资料助手').click();
    await tab.getByPlaceholder('输入问题，向产品资料助手提问…').waitFor();
    check(await ask.inputValue() === '另一个助手的草稿', '切换屏幕布局应保留同一助手的草稿');
    await tab.setViewportSize({ width: 1560, height: 980 });
    const product = apps[1];
    product.version++;
    product.name = '新版产品助手';
    await button('刷新应用').click();
    await tab.getByPlaceholder('输入问题，向新版产品助手提问…').waitFor();
    check(!await ask.inputValue(), '应用换版不能沿用旧草稿');
    await ask.fill('撤销授权前的草稿');
    apps.pop();
    await button('刷新应用').click();
    await text('当前应用已不可用').waitFor();
    product.name = '产品资料助手';
    apps.push(product);
    await tab.getByRole('button', { name: /刷新应用/ }).click();
    await text('产品资料助手').click();
    check(!await ask.inputValue(), '同一版本重新授权也不能恢复被清除的草稿');
    await text(app.name).click();
    check(await ask.inputValue() === '未收到回执', '刷新不能误删其他可用应用的草稿');
    await text('产品资料助手').click();
    await ask.fill('本部门的草稿');
    const department = tab.waitForResponse(response => response.url().endsWith('/ai/workspace') && response.request().headers()['x-dept-id'] === '5');
    await tab.locator('.department-switcher .ant-select').click();
    await tab.locator('.ant-select-item-option').filter({ hasText: '销售部' }).click();
    await department;
    await text('产品资料助手').click();
    check(!await ask.inputValue(), '部门切换后原草稿必须清空');
    thread.app_version--;
    await tab.reload();
    await text(thread.title).click();
    await text('应用已更新，此会话仅供查看。').waitFor();
    check(!await ask.count(), '旧版本会话不能继续提交');
    await tab.goto(origin + '/ai/apps');
    await row().waitFor();
    // 模拟浏览器离线事件，禁止在网络恢复时才发起之前的管理操作。
    await tab.evaluate(() => window.dispatchEvent(new Event('offline')));
    await row().getByText('测试连接').click();
    await text('连接不可用').waitFor();
    await tab.evaluate(() => window.dispatchEvent(new Event('online')));
    await row().getByText('测试连接').click();
    await text('连接测试成功').waitFor();
    await text('手动新增应用').click();
    const dialog = tab.getByRole('dialog');
    await dialog.getByPlaceholder('例如 企业知识助手').fill('测试助手');
    await dialog.locator('.ant-select').first().click();
    await text('Dify · company').click();
    await dialog.getByRole('button', { name: /保\s*存/ }).dblclick();
    await text('测试助手').waitFor();
    check(writes.filter(w => w.path === '/v1/sys/ai/apps').length === 1, '双击保存仅创建一次');
    await tab.getByRole('row').filter({ hasText: '产品资料助手' }).getByText(/编\s*辑/).click();
    const external = dialog.getByPlaceholder('填写 RAGFlow 中的 ID');
    check(await external.inputValue() === 'product_1', '编辑 RAGFlow 必须显示已有标识');
    await external.fill('invalid/value');
    await dialog.getByRole('button', { name: /保\s*存/ }).click();
    await text('请输入有效的 RAGFlow 标识').waitFor();
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await row().getByText(/编\s*辑/).click();
    await dialog.getByPlaceholder('例如 企业知识助手').fill('企业资料库');
    await dialog.getByRole('button', { name: /保\s*存/ }).click();
    await text('企业资料库').waitFor();
    check(writes.at(-1).body.version === 2 && writes.at(-1).body.external_id === '', '编辑须提交原版本和 Dify 空标识');
    await row().getByText(/授\s*权/).click();
    await dialog.locator('.ant-select-selection-item-remove').click();
    await dialog.getByRole('button', { name: /保\s*存/ }).click();
    await row().getByText('仅超级管理员').waitFor();
    check(writes.at(-1).body.version === 3 && writes.at(-1).body.role_ids.length === 0, '显式清空角色');
    for (const label of ['停用', '删除']) {
      await row().getByRole('button', { name: /更多操作/ }).click();
      await text(label).click();
      await tab.locator('.ant-popconfirm').getByRole('button', { name: /确\s*定/ }).click();
      if (label === '停用') await row().getByText('已停用').waitFor();
      else await text('企业资料库').waitFor({ state: 'hidden' });
    }
    check(writes.at(-1).method === 'DELETE' && writes.at(-1).version === '5', '删除应用携带原版本');
    await tab.goto(origin + '/ai/calls');
    await tab.locator('tbody').getByText('未知', { exact: true }).waitFor();
    await text('近 7 天').click();
    await tab.getByPlaceholder('搜索用户').fill('张明');
    await tab.getByRole('button', { name: /查\s*询/ }).click();
    await tab.locator('tbody').getByText(/详\s*情/).click();
    await text('TIMEOUT').waitFor();
    check(filters.at(-1).get('days') === '7' && filters.at(-1).get('keyword') === '张明', '调用筛选条件未正确传递');
    for (const admin of [true, false]) {
      superAdmin = admin;
      limited = admin; // 超管仅有查看码，普通用户持有全部操作码。
      await tab.goto(origin + '/ai/apps');
      await text('示例用户').waitFor();
      await text('产品资料助手').waitFor();
      check(!await text('手动新增应用').count() && !await text('接入应用').count()
        && (admin || !await text('平台连接').count()) && !await text('操作').count()
        && !await tab.locator('tbody button').count(), '只读用户不应有管理按钮');
    }
    check(!failures.length, failures.join(', '));
    return 'AI 工作台、应用管理和调用记录通过';
  } finally { await context.close(); }
}
