// 本地 Vite 独立浏览器样本。拦截业务接口和全部非本地请求。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext({ viewport: { width: 1450, height: 960 } });
  const tab = await context.newPage();
  tab.setDefaultTimeout(12000);
  const failures = [], writes = [];
  const check = (ok, error) => { if (!ok) failures.push(error); };
  const menus = [['ai', 'AI 应用', '/ai'], ['ai_apps', '应用管理', '/ai/apps']]
    .map(([name, title, path], index) => ({ name, title, path, id: index + 1, parent_id: index ? 1 : 0,
      component: name, type: index ? 2 : 1, visible: true, status: 1, sort: index, api_ids: [] }));
  const app = { id: 10, version: 2, name: '摘要应用', platform: 'dify', connection_name: '示例连接', external_id: '',
    kind: 'chat', enabled: true, role_ids: [], synced: true, fields: [
      { name: 'region', label: '区域', type: 'text', required: true },
      { name: 'topic', label: '主题', type: 'text', required: true },
    ], constants: { region: '华北', topic: '会议纪要' } };
  const { promise: testing, resolve: finishTest } = Promise.withResolvers();
  const { promise: discovering, resolve: finishDiscovery } = Promise.withResolvers();
  let reads = 0;
  tab.on('pageerror', error => failures.push(error.name));
  try {
    await context.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ state: {
      token: 'fixture-access', refreshToken: 'fixture-refresh', sessionId: 'fixture-session',
      expiresAt: Date.now() / 1000 + 3600, refreshExpiresAt: Date.now() / 1000 + 7200,
    }, version: 0 })));
    await context.route('**/*', route => {
      const request = route.request(), url = new URL(request.url()), path = url.pathname;
      if (url.origin !== origin) return route.abort();
      if (!path.startsWith('/v1/')) return route.continue();
      const send = (result, code = 200, msg = '') => route.fulfill({ json: { result, code, msg } });
      if (request.method() === 'GET') {
        switch (path) {
          case '/v1/sys/menu/my': return send({ list: menus, perm_codes: ['ai:app:list', 'ai:app:save'] });
          case '/v1/sys/dept/my': return send({ list: [] });
          case '/v1/sys/profile/': return send({ user: { id: 2, username: '示例', is_super_admin: true } });
          case '/v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
          case '/v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
          case '/v1/sys/ai/apps': return send({ list: [app], total: 1 });
          case '/v1/sys/ai/options': return send({ roles: [], connections: [{ name: app.connection_name, platform: 'dify' }] });
          case '/v1/sys/ai/connections': return send({ editable: true, allowed_bases: [], list: [] });
          case '/v1/sys/ai/resources': {
            if (++reads === 2) return send({}, 503, '识别暂时失败');
            const kind = reads === 3 ? 'workflow' : 'chat';
            return discovering.then(() => send({ list: [{ id: '', kind, name: app.name, fields: [...app.fields].reverse() }],
              protocol: 'dify', has_more: false, connection_id: 5, connection_version: 3 }));
          }
        }
      } else {
        if (path === '/v1/sys/ai/connections' && request.postDataJSON().test_only) return testing.then(() => send({}));
        if (path === '/v1/sys/ai/apps/10') {
          writes.push(request.postDataJSON());
          return send({ id: 10 });
        }
      }
      failures.push(path);
      return send({}, 400, '未登记接口');
    });
    const dialog = tab.getByRole('dialog').last();
    const save = dialog.getByRole('button', { name: /保\s*存/ });
    const discover = dialog.getByText('重新识别参数');
    await tab.goto(origin + '/ai/apps');
    await tab.getByRole('row').filter({ hasText: app.name }).getByText(/编\s*辑/).click();
    await dialog.getByLabel('区域').fill('华南');
    await Promise.all([tab.waitForRequest(r => r.url().includes('/sys/ai/resources')), discover.click()]);
    check(await dialog.getByLabel('应用类型').isDisabled(), '重新识别时仍可切换应用类型');
    finishDiscovery();
    await dialog.getByText('已识别 2 项参数').waitFor();
    check(await dialog.getByLabel('区域').inputValue() === '华南', '重新识别后区域丢失');
    check(await dialog.getByLabel('主题').inputValue() === '会议纪要', '重新识别后主题错位');
    await dialog.getByLabel('区域').fill('东北');
    await discover.click();
    await dialog.getByText('参数识别失败，请重新识别后再保存。').waitFor();
    check(await save.isDisabled(), '识别失败后仍可保存');
    check(await dialog.getByLabel('区域').inputValue() === '东北', '重新识别失败后区域错位');
    check(await dialog.getByLabel('主题').inputValue() === '会议纪要', '重新识别失败后主题错位');
    await dialog.getByLabel('主题').fill('');
    await discover.click();
    await dialog.getByText('未发现匹配资源，请核对应用类型和接入连接。').waitFor();
    check(await save.isDisabled() && !writes.length, '应用类型不匹配时不得保存');
    await discover.click();
    await dialog.getByText('已识别 2 项参数').waitFor();
    check(!await dialog.getByLabel('主题').inputValue(), '重新识别后不应恢复手动清空的固定值');
    await save.click();
    await dialog.waitFor({ state: 'hidden' });
    const submitted = writes[0];
    check(writes.length === 1 && submitted.constants.region === '东北' && !('topic' in submitted.constants)
      && submitted.connection_id === 5 && submitted.connection_version === 3 && submitted.sync_fields, '重试后应按参数名称提交最新值和连接版本');
    await tab.getByRole('row').filter({ hasText: app.name }).getByText(/编\s*辑/).click();
    await dialog.getByLabel('区域').fill('西南');
    await discover.click();
    await dialog.getByText('已识别 2 项参数').waitFor();
    await dialog.locator('.ant-select').last().click();
    await tab.locator('.ant-select-item-option').filter({ hasText: '工作流' }).click();
    await dialog.locator('.ant-select').last().click();
    await tab.locator('.ant-select-item-option:visible').filter({ hasText: '对话' }).click();
    check(await dialog.getByLabel('区域').inputValue() === '华北', '切换应用类型后不得带回旧草稿');
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await dialog.waitFor({ state: 'hidden' });
    await tab.getByText('平台连接', { exact: true }).click();
    await tab.getByText('新增连接', { exact: true }).click();
    await dialog.getByLabel('API 地址').fill('https://fixture.example.test/v1');
    await dialog.locator('input[type=password]').fill('fixture-only-not-a-key');
    const test = dialog.getByRole('button', { name: '测试连接' });
    await Promise.all([tab.waitForRequest(r => r.method() === 'POST' && r.url().endsWith('/sys/ai/connections')), test.click()]);
    check(await dialog.getByLabel('接入平台').isDisabled(), '连接测试时仍可切换平台');
    check(await dialog.getByLabel('连接名称').isDisabled(), '连接测试时仍能更改名称');
    finishTest();
    await dialog.getByText('连接测试成功').waitFor();
    check(await dialog.getByLabel('接入平台').isEnabled() && await dialog.getByLabel('连接名称').isEnabled(), '测试结束后应可继续编辑连接');
    if (failures.length) throw new Error(failures.join(', '));
    return '管理表单回归通过';
  } finally { finishDiscovery(); finishTest(); await context.close(); }
}
