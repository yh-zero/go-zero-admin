// 在前端开发服务或预览页面运行。新建浏览器上下文，所有业务请求只访问内存样本。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext();
  const menu = (id, title, name) => ({ id, title, name, path: '/sys/' + name,
    component: name, type: 2, parent_id: 0, visible: true, status: 1, sort: id });
  const menus = [menu(1, '角色管理', 'role'), menu(2, '文件管理', 'file'), menu(3, '审计日志', 'audit'),
    { ...menu(4, 'APP用户', 'app_user'), path: '/app/users' }];
  const role = { id: 19, name: '授权回归角色', code: 'role-test', status: 1, menu_ids: [], data_scope: 'SELF',
    description: '旧说明', sort: 0, read_data_scope: 'ALL', write_data_scope: 'DEPT', export_data_scope: 'INHERIT' };
  const impact = { bound_user_count: 3, departments: [{ id: 2, name: '财务部', user_count: 2 }],
    hidden_department_count: 1, has_global_binding: false, has_unassigned_binding: false, snapshot: 'a'.repeat(64) };
  const appUser = { id: 24, account: 'review@example.test', identity_kind: 'email', nickname: '审核样本',
    status: 'pending', review_reason: '', remark: '', avatar_url: '', created_at: 1 };
  const records = [
    { id: 1, username: '创建账号的管理员', module: 'sys/user', action: 'post' },
    { id: 2, username: '登录的管理员', module: 'sys/auth', action: 'login' },
    { id: 3, username: '历史操作人', module: 'sys/user', action: 'legacy-action' },
  ];
  const file = { id: 43, original_name: '清理回归样本.txt', size: 12, mime: 'text/plain',
    visibility: 'private', ref_count: 0, uploader_id: 9, created_at: 1, cleanup_pending: false };
  const writes = [], roleEdits = [], queries = [], fileQueries = [], reviews = [], unexpected = [];
  let detailReadFails = false, deleteAttempts = 0;
  const check = (condition, message) => { if (!condition) throw new Error(message); };
  const equal = (a, b) => JSON.stringify(a) === JSON.stringify(b);
  try {
    context.on('weberror', event => unexpected.push(new URL(event.page()?.url() ?? 'about:blank').pathname + ' ' + event.error().message));
    await context.addInitScript(expectedOrigin => {
      if (location.origin !== expectedOrigin) return;
      localStorage.setItem('go-zero-auth', JSON.stringify({ version: 0, state: {
        token: 'admin-test-access', refreshToken: 'admin-test-refresh', sessionId: 'admin-test-session',
        expiresAt: Date.now() / 1000 + 3600, refreshExpiresAt: Date.now() / 1000 + 7200,
      } }));
    }, origin);
    await context.route('**/*', route => {
      const request = route.request(), url = new URL(request.url()), path = url.pathname;
      if (url.origin === origin && !path.startsWith('/v1/')) return route.continue();
      const send = (result, code = 200, msg = '') => route.fulfill({ json: { code, result, msg } });
      if (url.origin === origin && request.method() === 'GET') {
        switch (path) {
          case '/v1/sys/dept/my': return send({ list: [] });
          case '/v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
          case '/v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
          case '/v1/sys/menu/my': return send({ list: menus });
          case '/v1/sys/menu/my/perm-codes': return send({ codes: ['sys:role:menus', 'sys:role:edit', 'sys:file:delete', 'sys:app:user:review'] });
          case '/v1/sys/profile/': return send({ user: { id: 9, username: 'fixture' } });
          case '/v1/sys/role/list': return send({ list: [role], total: 1 });
          case '/v1/sys/role/19': return detailReadFails ? send({}, 503, '暂时无法读取角色')
            : send(url.searchParams.get('include_menu_impact') === 'true' ? { role, menu_impact: impact } : { role });
          case '/v1/sys/menu/tree': return send({ list: menus });
          case '/v1/sys/app/users': {
            const filter = url.searchParams.get('status');
            const list = !filter || filter === appUser.status ? [appUser] : [];
            return send({ total: list.length, list });
          }
          case '/v1/sys/app/users/24': return send({ user: appUser });
          case '/v1/sys/audit/list': {
            const query = url.searchParams;
            queries.push(query);
            const list = records.filter(row => (!query.has('action') || row.action === query.get('action'))
              && (!query.has('module') || row.module === query.get('module')));
            return send({ total: list.length, list });
          }
          case '/v1/sys/file/stats': {
            const active = Number(deleteAttempts === 0), pending = Number(deleteAttempts === 1);
            return send({ total_files: active, total_bytes: active * file.size, public_files: 0, public_bytes: 0,
              private_files: active, private_bytes: active * file.size, cleanup_pending_files: pending, cleanup_pending_bytes: pending * file.size });
          }
          case '/v1/sys/file/list': {
            const includePending = url.searchParams.get('include_cleanup_pending') === 'true';
            fileQueries.push(includePending);
            const list = deleteAttempts < 2 && (!file.cleanup_pending || includePending) ? [file] : [];
            return send({ total: list.length, list });
          }
        }
      }
      if (url.origin === origin && path === '/v1/sys/role/19/menus' && request.method() === 'POST') {
        const body = request.postDataJSON();
        writes.push(body);
        if (!equal(body.expected_menu_ids, role.menu_ids) || body.expected_impact_snapshot !== impact.snapshot) return send({}, 409, '授权已变化');
        role.menu_ids = body.menu_ids;
        return send({});
      }
      if (url.origin === origin && path === '/v1/sys/role/19' && request.method() === 'PUT') {
        const body = request.postDataJSON();
        roleEdits.push(body);
        const { expected_scope_values, ...changes } = body;
        if (Object.entries(expected_scope_values ?? {}).some(([field, value]) => role[field] !== value)) {
          return send({}, 409, '角色的数据范围已变更');
        }
        Object.assign(role, changes);
        return send({});
      }
      if (url.origin === origin && path === '/v1/sys/file/43' && request.method() === 'DELETE') {
        deleteAttempts++;
        file.cleanup_pending = true;
        return deleteAttempts === 1 ? send({}, 500, '存储清理失败，请重试删除') : send({});
      }
      if (url.origin === origin && path === '/v1/sys/app/users/24/review' && request.method() === 'POST') {
        const decision = request.postDataJSON();
        reviews.push(decision);
        if (decision.expected_status !== appUser.status || decision.expected_reason !== appUser.review_reason) {
          return send({}, 409, '审核决定已变更');
        }
        appUser.status = decision.status;
        appUser.review_reason = decision.reason;
        return send({});
      }
      unexpected.push(request.method() + ' ' + path);
      return route.abort();
    });
    await checkRoleConflict();
    await checkRoleEdits();
    if (new URL(page.url()).searchParams.get('check') === 'role-authorization') {
      check(!unexpected.length, '角色验收出现意外请求：' + unexpected.join(', '));
      return 'PASS：角色资料独立保存、范围旧值冲突与重读、首次展示的授权基线、绑定影响与菜单冲突';
    }
    const tab = await context.newPage();
    await checkAuditFilters(tab);
    await checkFileCleanup(tab);
    await checkAppReviewConflict(tab);
    check(!unexpected.length, '页面异常或意外请求 ' + unexpected.join(', '));
    return 'PASS：角色授权并发冲突、App 审核冲突、审计动作筛选、文件清理重试';
  } finally { await context.close(); }

  async function checkRoleConflict() {
    const open = async tab => {
      await tab.getByRole('button', { name: '功能授权', exact: true }).click();
      const dialog = tab.getByRole('dialog', { name: /功能授权/ });
      await dialog.getByRole('checkbox', { name: /入口：文件管理/ }).waitFor();
      return dialog;
    };
    const [firstTab, lastTab] = await Promise.all([context.newPage(), context.newPage()]);
    await Promise.all([firstTab, lastTab].map(tab => tab.goto(origin + '/sys/role')));
    const [first, last] = await Promise.all([open(firstTab), open(lastTab)]);
    const box = (dialog, title) => dialog.getByRole('checkbox', { name: new RegExp('入口：' + title) });
    const save = dialog => dialog.getByRole('button', { name: '保存授权' });
    await box(first, '文件管理').check();
    await first.getByText('绑定用户 3 人', { exact: true }).waitFor();
    await first.getByText('其他 1 个部门', { exact: true }).waitFor();
    await first.getByLabel('新增授权').getByText('文件管理', { exact: true }).waitFor();
    await box(last, '审计日志').check();
    const firstSave = firstTab.waitForResponse(response => new URL(response.url()).pathname === '/v1/sys/role/19/menus');
    await save(first).click();
    await firstSave;
    check(equal(role.menu_ids, [2]), '从空授权保存后应有文件管理权限');
    await first.waitFor({ state: 'hidden' });
    await save(last).click();
    const reload = last.getByRole('button', { name: '加载最新授权' });
    await last.getByText('角色授权已被其他管理员修改').waitFor();
    check(equal(writes[1].menu_ids, [3]) && equal(writes[1].expected_menu_ids, []), '后保存者必须提交编辑前看到的授权');
    check(equal(role.menu_ids, [2]) && await save(last).isDisabled(), '冲突后保留先前授权并禁止重提旧草稿');
    detailReadFails = true;
    await reload.click();
    await last.getByText('授权数据暂时不可用', { exact: false }).waitFor();
    check(await save(last).isDisabled(), '重新加载失败时继续阻止保存');
    detailReadFails = false;
    await reload.click();
    await reload.waitFor({ state: 'hidden' });
    check(await box(last, '文件管理').isChecked() && !(await box(last, '审计日志').isChecked()), '显式加载应显示服务端最新授权');
    await box(last, '审计日志').check();
    await save(last).click();
    await last.waitFor({ state: 'hidden' });
    check(equal(role.menu_ids, [2, 3]) && equal(writes[2].expected_menu_ids, [2]), '重新编辑后保留两人的授权');
    const clear = await open(lastTab);
    await box(clear, '文件管理').uncheck();
    await box(clear, '审计日志').uncheck();
    await clear.getByLabel('撤销授权').getByText('审计日志', { exact: true }).waitFor();
    await save(clear).click();
    await clear.waitFor({ state: 'hidden' });
    check(writes.length === 4 && equal(role.menu_ids, []) && equal(writes[3].expected_menu_ids, [2, 3]), '允许从最新集合显式清空授权');
    const staleImpact = await open(lastTab);
    await box(staleImpact, '文件管理').check();
    impact.snapshot = 'b'.repeat(64);
    impact.hidden_department_count = 2;
    await save(staleImpact).click();
    await staleImpact.getByRole('button', { name: '加载最新授权' }).click();
    await staleImpact.getByText('其他 2 个部门', { exact: true }).waitFor();
    check(equal(role.menu_ids, []) && !(await box(staleImpact, '文件管理').isChecked()), '绑定变化应拒绝旧预览，重读后清空旧草稿');

    const untouchedTab = await context.newPage();
    await untouchedTab.goto(origin + '/sys/role');
    const untouched = await open(untouchedTab);
    role.menu_ids = [3];
    await untouchedTab.clock.setFixedTime(new Date(Date.now() + 60000));
    await untouchedTab.evaluate(() => window.dispatchEvent(new Event('offline')));
    const refreshed = untouchedTab.waitForResponse(response => new URL(response.url()).searchParams.get('include_menu_impact') === 'true');
    await untouchedTab.evaluate(() => window.dispatchEvent(new Event('online')));
    await refreshed;
    await untouched.getByText('角色授权已被其他管理员修改').waitFor();
    check(await save(untouched).isDisabled(), '首次勾选前刷新也必须保留打开时的基线');
    await untouched.getByRole('button', { name: '加载最新授权' }).click();
    check(await box(untouched, '审计日志').isChecked(), '只有显式重读才能采用新菜单');
    await untouchedTab.close();
  }

  async function checkRoleEdits() {
    const [scopeTab, notesTab] = await Promise.all([context.newPage(), context.newPage()]);
    await Promise.all([scopeTab, notesTab].map(tab => tab.goto(origin + '/sys/role')));
    const open = async tab => {
      await tab.getByRole('button', { name: /^编\s*辑$/ }).click();
      const dialog = tab.getByRole('dialog', { name: '编辑角色' });
      // 对话框骨架先挂载，等详情回填后再模拟输入，避免输入与表单初始化竞争。
      await dialog.locator('input[value="授权回归角色"]:enabled').waitFor();
      return dialog;
    };
    const chooseWriteScope = async (tab, dialog, label) => {
      await dialog.getByRole('combobox', { name: '用户写入范围' }).click();
      await tab.locator('.ant-select-item-option').filter({ hasText: label }).click();
    };
    const save = dialog => dialog.getByRole('button', { name: /^保\s*存$/ });
    const [scope, notes] = await Promise.all([open(scopeTab), open(notesTab)]);
    await notes.getByRole('textbox', { name: '说明' }).fill('并行编辑说明');
    await chooseWriteScope(scopeTab, scope, '仅本人');
    await save(scope).click();
    await scope.waitFor({ state: 'hidden' });
    check(equal(roleEdits[0], { write_data_scope: 'SELF', expected_scope_values: { write_data_scope: 'DEPT' } }), '范围提交应仅包含更改值及同字段原值');
    await save(notes).click();
    await notes.waitFor({ state: 'hidden' });
    check(equal(roleEdits[1], { description: '并行编辑说明' }) && role.write_data_scope === 'SELF', '编辑说明应保留另一位管理员新收紧的范围');
    const editing = await open(notesTab);
    await chooseWriteScope(notesTab, editing, '全部数据');
    role.write_data_scope = 'DEPT';
    await save(editing).click();
    const reload = editing.getByRole('button', { name: '重新加载角色' });
    await reload.waitFor();
    check(await save(editing).isDisabled() && role.write_data_scope === 'DEPT', '同字段冲突应保留服务端范围并禁止重提');
    detailReadFails = true;
    await reload.click();
    await editing.getByText('暂时无法读取角色', { exact: false }).first().waitFor();
    check(await save(editing).isDisabled(), '重读失败后应继续拒绝原草稿');
    detailReadFails = false;
    await reload.click();
    await reload.waitFor({ state: 'hidden' });
    await chooseWriteScope(notesTab, editing, '仅本人');
    await save(editing).click();
    await editing.waitFor({ state: 'hidden' });
    check(roleEdits.at(-1).expected_scope_values.write_data_scope === 'DEPT' && role.write_data_scope === 'SELF', '重读后应使用最新范围重建编辑基线');
    await Promise.all([scopeTab.close(), notesTab.close()]);
  }

  async function checkAuditFilters(tab) {
    await tab.goto(origin + '/sys/audit');
    const action = tab.getByRole('combobox', { name: '动作', exact: true });
    const submit = () => tab.getByRole('button', { name: /^查\s*询$/ }).click();
    const visible = user => tab.getByRole('cell', { name: user, exact: true }).waitFor();
    await visible('历史操作人');
    for (const [label, value, user] of [['POST', 'post', '创建账号的管理员'], ['登录', 'login', '登录的管理员']]) {
      await action.fill('');
      await action.click();
      await tab.locator('.ant-select-item-option').filter({ hasText: label }).click();
      await submit();
      await visible(user);
      check(queries.at(-1).get('action') === value, '选择动作后应按实际存储值查询：' + value);
    }
    await action.fill('legacy-action');
    await submit();
    await visible('历史操作人');
    check(queries.at(-1).get('action') === 'legacy-action', '应保留手输的历史动作');
    await action.fill('');
    await tab.getByRole('textbox', { name: '模块', exact: true }).fill('sys/user');
    await submit();
    await visible('创建账号的管理员');
    check(!queries.at(-1).has('action') && queries.at(-1).get('module') === 'sys/user', '清空动作应保留其他筛选');
    await tab.getByRole('button', { name: /^重\s*置$/ }).click();
    await visible('登录的管理员');
    check(!(await action.inputValue()) && !(await tab.getByRole('textbox', { name: '模块', exact: true }).inputValue()), '重置应清空筛选');
  }

  async function checkFileCleanup(tab) {
    await tab.goto(origin + '/sys/file');
    const row = tab.getByRole('row').filter({ hasText: file.original_name });
    await row.getByRole('button', { name: '访问链接' }).waitFor();
    const confirm = tab.getByRole('button', { name: /^确\s*定$/ });
    await row.getByRole('button', { name: /^删\s*除$/ }).click();
    await confirm.click();
    await tab.getByText('存储清理失败，请重试删除', { exact: true }).waitFor();
    await row.getByText('待确认清理').waitFor();
    await tab.reload();
    await row.getByText('待确认清理').waitFor();
    check(fileQueries.length >= 3 && fileQueries.every(Boolean), '文件中心首次、删除失败后及整页刷新都应显式查询待清理文件');
    check(deleteAttempts === 1 && !(await row.getByRole('button', { name: '访问链接' }).count()), '刷新后保留待清理记录，禁止获取链接');
    await row.getByRole('button', { name: '重试清理' }).click();
    await confirm.click();
    await row.waitFor({ state: 'hidden' });
    check(deleteAttempts === 2, '重试必须清理同一文件且只提交一次');
  }

  async function checkAppReviewConflict(tab) {
    await tab.goto(origin + '/app/users');
    const filter = tab.locator('.filter-card');
    await filter.getByRole('combobox', { name: '状态' }).click();
    await tab.locator('.ant-select-item-option').filter({ hasText: '待审核' }).click();
    await filter.getByRole('button', { name: /查\s*询/ }).click();
    await tab.getByRole('row').filter({ hasText: appUser.account }).getByRole('button', { name: /审\s*核$/ }).click();
    const dialog = tab.getByRole('dialog', { name: '审核APP用户' });
    const reason = dialog.getByRole('textbox', { name: '审核说明' });
    await reason.fill('后提交的说明');
    // 另一个审核人已提交，此记录将在刷新后离开「待审核」列表。
    appUser.status = 'active';
    appUser.review_reason = '首位审核人的说明';
    const save = dialog.getByRole('button', { name: '保存审核结果' });
    await save.click();
    await tab.getByText('暂无匹配用户').waitFor();
    await dialog.getByText('审核冲突，此次修改未保存').waitFor();
    await dialog.getByText(/最新状态：已启用。审核说明：首位审核人的说明/).waitFor();
    check(reviews.length === 1 && reviews[0].expected_status === 'pending' && reviews[0].expected_reason === '', '必须提交打开弹窗时的审核快照');
    check(await save.isDisabled() && (await reason.inputValue()) === '后提交的说明', '冲突后应保留草稿并禁止再次提交');
    check(appUser.review_reason === '首位审核人的说明', '先保存的审核决定应保留');
  }
}
