// 在本地 Vite 页面用 playwright-cli run-code --filename 执行。业务请求只访问当前浏览器的样本。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext();
  const tab = await context.newPage();
  tab.setDefaultTimeout(10_000);
  const check = (condition, reason) => { if (!condition) throw new Error(reason); };
  const entry = (id, title, name, path) => ({ id, title, name, path, component: name, type: 2,
    status: 1, visible: true, parent_id: 0, sort: 0, api_ids: [] });
  const resource = { ...entry(17, '菜单管理', 'menu', '/sys/menu'), api_ids: [83] };
  const menus = [resource, entry(18, '通知中心', 'notification_center', '/sys/notifications')];
  const api = { id: 83, method: 'GET', path: '/v1/fixture/items' };
  const task = { id: 75, type: 'users', status: 'succeeded', result_name: 'users-sample.csv', total_rows: 1, created_at: 1 };
  const csv = 'id,username\n1,fixture\n';
  const unexpected = [], writes = [], downloads = [];
  let departments = [{ id: 2, name: '测试二部' }], reply = 403, heldRequest;
  tab.on('download', download => downloads.push(download));
  try {
    await context.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ version: 0, state: {
      token: 'fixture-access', refreshToken: 'fixture-refresh', sessionId: 'fixture-session',
      expiresAt: Date.now() / 1000 + 3600, refreshExpiresAt: Date.now() / 1000 + 7200,
    } })));
    await context.route('**/*', route => {
      const request = route.request(), url = new URL(request.url()), path = url.pathname;
      if (url.origin === origin && !path.startsWith('/v1/')) return route.continue();
      const send = (result, code = 200, msg = '') => route.fulfill({ json: { code, msg, result } });
      if (url.origin === origin && request.method() === 'GET') {
        switch (path) {
          case '/v1/sys/dept/my': return send({ list: departments });
          case '/v1/sys/menu/my':
          case '/v1/sys/menu/tree': return send({ list: menus });
          case '/v1/sys/menu/my/perm-codes': return send({ codes: ['sys:menu:edit', 'sys:export:manage'] });
          case '/v1/sys/profile/': return send({ user: { id: 6, username: 'fixture' } });
          case '/v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
          case '/v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
          case '/v1/sys/menu/17': return send({ menu: resource });
          case '/v1/sys/api/list': return send({ list: [api], total: 1 });
          case '/v1/sys/export/tasks': return send({ list: [task], total: 1 });
          case '/v1/sys/export/tasks/75/download':
            if (reply === 'hold') { heldRequest(route); return; }
            if (reply === 200) return route.fulfill({ contentType: 'text/csv; charset=utf-8', body: csv });
            return send({}, reply, '样本下载被拒绝 ' + reply);
        }
      }
      if (url.origin === origin && path === '/v1/sys/menu/17' && request.method() === 'PUT') {
        const body = request.postDataJSON();
        writes.push(body);
        Object.assign(resource, body);
        return send({});
      }
      unexpected.push(request.method() + ' ' + path);
      return route.abort();
    });
    await tab.goto(origin + '/sys/menu');
    const edit = tab.getByRole('row').filter({ hasText: '菜单管理' }).getByRole('button', { name: '编辑' });
    const dialog = tab.getByRole('dialog', { name: '编辑菜单' });
    const save = async () => {
      await dialog.getByRole('button', { name: /确\s*定/ }).click();
      await dialog.waitFor({ state: 'hidden' });
    };
    await edit.click();
    await dialog.getByText('GET ' + api.path, { exact: true }).waitFor();
    await dialog.getByLabel('排序').fill('4');
    await save();
    check(writes.length === 1 && writes[0].sort === 4 && !Object.hasOwn(writes[0], 'api_ids'), '普通编辑必须省略 api_ids');
    await edit.click();
    await dialog.getByText('GET ' + api.path, { exact: true }).waitFor();
    await dialog.locator('.ant-select-selection-item-remove').click();
    await save();
    check(writes.length === 2 && JSON.stringify(writes[1].api_ids) === '[]', '移除最后一个关联必须发送显式空数组');

    await tab.goto(origin + '/sys/notifications?tab=exports');
    const download = tab.getByRole('row').filter({ hasText: '#75' }).getByRole('button', { name: /下\s*载/ });
    for (const code of [403, 404]) {
      reply = code;
      await download.click();
      await tab.getByText('样本下载被拒绝 ' + code, { exact: true }).waitFor();
      check(downloads.length === 0, 'JSON 错误响应触发了文件下载');
    }
    reply = 200;
    const [file] = await Promise.all([tab.waitForEvent('download'), download.click()]);
    check(file.suggestedFilename() === task.result_name && await file.failure() === null, 'CSV 下载文件名或状态错误');
    let content = '';
    for await (const chunk of await file.createReadStream()) content += chunk.toString();
    check(content === csv, '下载内容与导出结果不符');

    const department = tab.getByRole('combobox', { name: '切换部门' });
    await department.click();
    await tab.getByText('测试二部', { exact: true }).click();
    await tab.locator('.department-switcher').getByText('测试二部').waitFor();
    await tab.clock.install();
    reply = 'hold';
    const held = new Promise(resolve => { heldRequest = resolve; });
    const [route] = await Promise.all([held,
      tab.waitForRequest(request => new URL(request.url()).pathname === '/v1/sys/export/tasks/75/download'), download.click()]);
    check(route.request().headers()['x-dept-id'] === '2', '待下载请求未使用所选部门');
    // 下载过程中按钮锁定。重连时部门列表可自动刷新，所选部门消失会切回默认部门。
    departments = [];
    await tab.clock.fastForward(31_000);
    await context.setOffline(true);
    await context.setOffline(false);
    await tab.locator('.department-switcher').getByText('默认部门').waitFor();
    const completed = tab.waitForEvent('requestfinished', { predicate: request => request === route.request() });
    await route.fulfill({ contentType: 'text/csv', body: csv });
    await completed;
    await tab.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    check(downloads.length === 1, '部门切换后仍下载了旧响应');
    check(unexpected.length === 0, '未覆盖的业务请求 ' + unexpected.join(', '));
    return '菜单关联回显、省略、清空；403/404、CSV 下载、部门切换后旧响应丢弃均通过';
  } catch (error) {
    throw new Error(String(error) + '\n' + (await tab.locator('body').ariaSnapshot()).slice(-2400) + '\n' + unexpected.join(', '));
  } finally {
    await context.close();
  }
}
