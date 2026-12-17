// 在本地 Vite 页面用 playwright-cli run-code --filename 执行，业务请求全部使用浏览器样本。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext();
  const tab = await context.newPage();
  tab.setDefaultTimeout(10_000);
  const check = (ok, reason) => { if (!ok) throw new Error(reason); };
  const menu = (id, name) => ({ id, name, title: name, component: name, path: '/sys/' + name,
    parent_id: 0, type: 2, status: 1, visible: true, sort: id });
  const root = { id: 1, parent_id: 0, name: '根部门', status: 1, sort: 0, members_visible: true, member_count: 0 };
  const departments = [root], writes = [], unexpected = [];
  tab.on('pageerror', error => unexpected.push(error.name));
  let failTree = true, failEdit = true;
  try {
    await context.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ version: 0, state: {
      token: 'fixture-access', sessionId: 'fixture-session', expiresAt: Date.now() / 1000 + 3600,
      refreshToken: 'fixture-refresh', refreshExpiresAt: Date.now() / 1000 + 7200,
    } })));
    await context.route('**/*', route => {
      const request = route.request(), url = new URL(request.url());
      if (url.origin === origin && !url.pathname.startsWith('/v1/')) return route.continue();
      const send = (result, code = 200, msg = '') => route.fulfill({ json: { code, msg, result } });
      const action = request.method() + ' ' + url.pathname;
      if (url.origin === origin) switch (action) {
        case 'GET /v1/sys/dept/my': return send({ list: [root] });
        case 'GET /v1/sys/menu/my': return send({ list: [menu(1, 'dept'), menu(2, 'user')],
          perm_codes: ['sys:dept:add', 'sys:dept:edit', 'sys:dept:delete'] });
        case 'GET /v1/sys/profile/': return send({ user: { id: 6, username: 'fixture' } });
        case 'GET /v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
        case 'GET /v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
        case 'GET /v1/sys/user/list':
          if (url.searchParams.get('dept_id') === '2' && departments.length === 1) unexpected.push('查询已删部门');
          return send({ list: [], total: 0 });
        case 'GET /v1/sys/dept/tree':
          return failTree ? send({}, 503, '部门树加载失败') : send({ list: departments });
        case 'POST /v1/sys/dept/create':
          writes.push(request.postDataJSON());
          departments.push({ ...root, id: 2, ...writes.at(-1) });
          return send({});
        case 'PUT /v1/sys/dept/2':
          writes.push(request.postDataJSON());
          if (failEdit) return send({}, 409, '部门编辑冲突');
          Object.assign(departments[1], writes.at(-1));
          return send({});
        case 'DELETE /v1/sys/dept/2':
          writes.push('删除');
          departments.pop();
          return send({});
      }
      unexpected.push(action);
      return route.abort();
    });
    await tab.goto(origin + '/sys/dept');
    const button = name => tab.getByRole('button', { name });
    const dialog = tab.getByRole('dialog');
    const name = dialog.getByLabel('部门名称');
    const save = dialog.getByRole('button', { name: /确\s*定/ });
    await button('重新加载').waitFor();
    check(await button('新增部门').isDisabled(), '加载失败时不能提交默认部门');
    failTree = false;
    await button('重新加载').click();
    await button('新增子部门').click();
    await name.fill('子部门');
    await save.dblclick();
    await dialog.waitFor({ state: 'hidden' });
    check(writes.length === 1 && writes[0].parent_id === 1, '双击只能新增一次');
    const expand = tab.getByRole('treeitem', { name: /根部门/ }).getByRole('img', { name: 'plus-square' });
    if (await expand.isVisible()) await expand.click();
    await tab.getByText('子部门', { exact: true }).click();
    await button(/编\s*辑/).click();
    await name.fill('新名称');
    await save.click();
    await tab.getByText('部门编辑冲突', { exact: true }).waitFor();
    check(await name.inputValue() === '新名称', '保存失败后必须保留草稿');
    failEdit = false;
    await save.click();
    await tab.getByRole('heading', { name: '新名称' }).waitFor();
    check(writes.length === 3 && Object.keys(writes[2]).join() === 'name', '仅提交编辑过的字段');
    await button(/删\s*除/).click();
    await button(/确\s*定/).click();
    await tab.getByRole('heading', { name: '根部门' }).waitFor();
    check(writes.length === 4 && writes[3] === '删除' && !unexpected.length, '删除或刷新异常 ' + unexpected.join());
    return '通过部门加载失败、双击新增、编辑冲突重试、部分更新及删除刷新';
  } finally {
    await context.close();
  }
}
