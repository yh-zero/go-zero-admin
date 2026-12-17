// 在本地 Vite 页面执行，接口样本隔离在新建的浏览器上下文。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext();
  const tab = await context.newPage();
  tab.setDefaultTimeout(10_000);
  const check = (value, reason) => { if (!value) throw new Error(reason); };
  const equal = (left, right) => JSON.stringify(left) === JSON.stringify(right);
  const menu = (id, title, name) => ({ id, title, name, path: '/sys/' + name,
    parent_id: 0, type: 2, component: name, perm_code: '', icon: '', sort: 0, visible: true, status: 1, api_ids: [] });
  const resource = menu(1, '菜单管理', 'menu');
  const menus = [resource, menu(2, '字典管理', 'dict'), menu(3, '用户管理', 'user'), menu(4, '审计日志', 'audit')];
  const dictionary = { id: 8, name: '分类', code: 'category', description: '说明', status: 1, items: [{ label: '普通', value: 'a', sort: 0 }] };
  const menuEdits = [], dictEdits = [], tasks = [], unexpected = [];
  let codes = [], listReads = 0, failDetail = true, denyExport = false, reassigned = false;
  tab.on('pageerror', error => unexpected.push(error.message));
  try {
    await context.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ version: 0, state: {
      token: crypto.randomUUID(), refreshToken: crypto.randomUUID(), sessionId: crypto.randomUUID(),
      expiresAt: Date.now() / 1000 + 3600, refreshExpiresAt: Date.now() / 1000 + 7200,
    } })));
    await context.route('**/*', route => {
      const request = route.request(), url = new URL(request.url());
      if (url.origin === origin && !url.pathname.startsWith('/v1/')) return route.continue();
      const send = (result, code = 200, msg = '') => route.fulfill({ json: { code, msg, result } });
      const action = request.method() + ' ' + url.pathname;
      if (url.origin === origin) switch (action) {
        case 'GET /v1/sys/dept/my':
        case 'GET /v1/sys/dept/tree': return send({ list: [] });
        case 'GET /v1/sys/menu/my': return send({ list: menus, perm_codes: codes });
        case 'GET /v1/sys/profile/': return send({ user: { id: 6, username: 'fixture' } });
        case 'GET /v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
        case 'GET /v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
        case 'GET /v1/sys/menu/tree': return send({ list: menus });
        case 'GET /v1/sys/menu/1': return send({ menu: resource });
        case 'GET /v1/sys/user/list':
        case 'GET /v1/sys/audit/list':
        case 'GET /v1/sys/api/list': return send({ list: [], total: 0 });
        case 'GET /v1/sys/dict/list': return send({ list: [dictionary], total: 1 });
        case 'GET /v1/sys/dict/code/category': return failDetail ? send({}, 503, '详情不可用')
          : send({ dict: reassigned ? { ...dictionary, id: 9, name: '另一条字典' } : dictionary });
        case 'PUT /v1/sys/menu/1':
          menuEdits.push(request.postDataJSON());
          if (menuEdits.length === 1) { resource.title = '最新菜单'; return send({}, 409, '菜单冲突'); }
          resource.title = menuEdits.at(-1).title;
          return send({});
        case 'PUT /v1/sys/dict/8':
          dictEdits.push(request.postDataJSON());
          if (dictEdits.length === 1) { dictionary.description = '最新说明'; return send({}, 409, '字典冲突'); }
          dictionary.description = dictEdits.at(-1).description;
          return send({});
        case 'GET /v1/sys/export/tasks':
          listReads++;
          return send({ list: tasks, total: tasks.length });
        case 'POST /v1/sys/export/tasks':
          if (denyExport) return send({}, 403, '导出授权已收回');
          tasks.unshift({ ...request.postDataJSON(), id: 100 + tasks.length, created_at: 1, status: 'succeeded' });
          return send({ task: tasks[0] });
      }
      unexpected.push(action);
      return route.abort();
    });
    const go = name => tab.getByRole('menuitem', { name }).click();
    const button = name => tab.getByRole('button', { name });
    const exportsTab = tab.getByRole('tab', { name: '导出任务' });
    const personal = tab.getByRole('tab', { name: /我的通知/ });
    await tab.goto(origin + '/sys/audit');
    await tab.getByText('操作记录', { exact: true }).waitFor();
    check(!await tab.getByTestId('audit-export-button').count(), '仅有审计菜单时仍显示导出');
    await button('通知中心').click();
    await personal.waitFor();
    await tab.goto(origin + '/sys/notifications?tab=exports');
    await personal.waitFor();
    check(!await exportsTab.count() && !listReads, '未授权直接访问导出页签触发了任务读取');
    codes = ['sys:export:manage', 'sys:dict:edit', 'sys:menu:edit'];
    await tab.reload();
    await tab.getByText('异步导出任务', { exact: true }).waitFor();
    const seeTasks = async id => {
      await button('通知中心').click();
      await exportsTab.click();
      await tab.getByRole('row').filter({ hasText: '#' + id }).waitFor();
    };
    await go('用户管理');
    const userExport = tab.getByTestId('user-export-button');
    await userExport.waitFor();
    check(!await button('新增用户').count(), '仅有导出权限时不应允许新增');
    await userExport.click();
    await tab.getByText('导出任务已创建，可在通知中心查看', { exact: true }).waitFor();
    await seeTasks(100);
    check(tasks[0].type === 'users' && listReads === 2, '用户导出后复用了旧的空列表');
    await go('审计日志');
    const auditExport = tab.getByTestId('audit-export-button');
    denyExport = true;
    await auditExport.click();
    await tab.getByText('导出授权已收回', { exact: true }).waitFor();
    check(tasks.length === 1, '拒绝导出后创建了任务');
    denyExport = false;
    await auditExport.click();
    await seeTasks(101);
    check(tasks[0].type === 'audit' && listReads === 3, '审计导出后未更新任务列表');

    const edit = label => tab.getByRole('row').filter({ hasText: label }).getByRole('button', { name: /编\s*辑/ }).click();
    const dialog = tab.getByRole('dialog');
    const save = dialog.getByRole('button', { name: /确\s*定/ });
    const close = () => dialog.waitFor({ state: 'hidden' });
    await go('菜单管理');
    await edit('菜单管理');
    const title = dialog.getByLabel('菜单名称');
    await title.fill('草稿');
    await save.click();
    await button('重新加载菜单').waitFor();
    check(await title.inputValue() === '草稿' && await save.isDisabled(), '菜单冲突丢失草稿或仍可覆盖');
    await button('重新加载菜单').click();
    await button('重新加载菜单').waitFor({ state: 'hidden' });
    check(await title.inputValue() === '最新菜单', '菜单未刷新为新值');
    await title.fill('新菜单');
    await save.click();
    await close();
    check(equal(menuEdits, [{ title: '草稿', expected_values: { title: '菜单管理' } },
      { title: '新菜单', expected_values: { title: '最新菜单' } }]), '菜单保存夹带了非修改字段或重载未更新原值');

    await go('字典管理');
    await edit('分类');
    await button('重新加载').waitFor();
    check(await save.isDisabled(), '字典详情失败时允许保存');
    failDetail = false;
    await button('重新加载').click();
    const description = dialog.getByLabel('描述');
    await description.fill('草稿');
    await save.click();
    await button('重新加载字典').waitFor();
    check(await description.inputValue() === '草稿' && await save.isDisabled(), '字典冲突丢失草稿或仍可覆盖');
    await button('重新加载字典').click();
    await button('重新加载字典').waitFor({ state: 'hidden' });
    check(await description.inputValue() === '最新说明', '字典未刷新为新值');
    await description.fill('');
    await save.click();
    await close();
    check(equal(dictEdits, [{ description: '草稿', expected_values: { description: '说明' } },
      { description: '', expected_values: { description: '最新说明' } }]), '字典保存覆盖了无关字段或没有显式清空');
    await edit('分类');
    await save.click();
    await close();
    check(dictEdits.length === 2, '未修改字典也发送了请求');
    reassigned = true;
    await edit('分类');
    await dialog.getByText('字典编码或归属已变化，请关闭后刷新列表。').waitFor();
    check(await save.isDisabled() && dictEdits.length === 2, '字典编码被复用后仍可编辑其他记录');
    check(unexpected.length === 0, unexpected.join(', '));
    return '通知与导出权限、跨页刷新、菜单和字典最小提交、详情失败、冲突重载通过';
  } finally { await context.close(); }
}
