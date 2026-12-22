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
  const codes = ['sys:menu:edit', 'sys:export:manage'];
  let menuReads = 0, profileReads = 0, countReads = 0, legacyReads = 0, failMenus = false;
  let menuCodes = codes, failLegacy = false;
  let unread = 7, holdCount, holdList, listReads = 0, failList = false;
  let departments = [{ id: 2, name: '测试二部' }], reply = 403, heldRequest;
  let failDepartments = true, releaseDepartments;
  const initialDepartments = new Promise(resolve => { releaseDepartments = resolve; });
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
          case '/v1/sys/dept/my':
            if (url.searchParams.get('compact') !== 'true' || request.headers()['x-dept-id']) unexpected.push('可选部门参数或请求头错误');
            if (failDepartments) return initialDepartments.then(() => route.fulfill({ status: 503, json: { code: 503, msg: '可选部门暂不可用' } }));
            return send({ list: departments });
          case '/v1/sys/menu/my':
            menuReads++;
            if (failMenus) return send({}, 503, '菜单暂不可用');
            return send({ list: menus, perm_codes: menuCodes });
          case '/v1/sys/menu/my/perm-codes':
            legacyReads++;
            return failLegacy ? send({}, 503, '权限码暂不可用') : send({ codes });
          case '/v1/sys/menu/tree': return send({ list: menus });
          case '/v1/sys/profile/':
            profileReads++;
            return send({ user: { id: 6, username: 'fixture' } });
          case '/v1/sys/notification/my':
            if (url.searchParams.get('unread_count_only') === 'true') {
              countReads++;
              if (holdCount) { holdCount(route); holdCount = undefined; return; }
              return send({ list: [], total: unread, unread_count: unread });
            }
            listReads++;
            if (holdList) { holdList(route); holdList = undefined; return; }
            if (failList) return send({}, 503, '通知列表暂不可用');
            return send({ list: [], total: unread, unread_count: unread });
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
      if (url.origin === origin && path === '/v1/sys/notification/my/read' && request.method() === 'POST' && request.postDataJSON().all) {
        unread = 0;
        return send({});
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
    // 默认部门下保持列表请求未完成，菜单和资料必须都能返回。
    await Promise.all([tab.waitForRequest('**/v1/sys/dept/my?compact=true'), tab.waitForResponse('**/v1/sys/menu/my'),
      tab.waitForResponse('**/v1/sys/profile/'), tab.goto(origin + '/sys/menu')]);
    const edit = tab.getByRole('row').filter({ hasText: '菜单管理' }).getByRole('button', { name: '编辑' });
    const dialog = tab.getByRole('dialog', { name: '编辑菜单' });
    const save = async () => {
      await dialog.getByRole('button', { name: /确\s*定/ }).click();
      await dialog.waitFor({ state: 'hidden' });
    };
    releaseDepartments();
    await tab.getByText('暂时无法加载数据', { exact: true }).waitFor();
    check(await edit.count() === 0, '可选部门加载失败后仍允许编辑');
    failDepartments = false;
    await tab.getByRole('button', { name: '重新加载', exact: true }).click();
    await edit.waitFor();
    await tab.locator('.ant-badge-count[title="7"]').waitFor();
    check(menuReads === 1 && profileReads === 1 && countReads === 1 && !legacyReads && !listReads, '首屏菜单权限、资料与未读数应各读取一次');
    failMenus = true;
    await tab.reload();
    await tab.getByText('暂时无法加载数据', { exact: true }).waitFor();
    check(await edit.count() === 0, '菜单刷新失败时仍有编辑入口');
    failMenus = false;
    await tab.getByRole('button', { name: '重新加载' }).click();
    await edit.click();
    await dialog.getByText('GET ' + api.path, { exact: true }).waitFor();
    await dialog.getByLabel('排序').fill('4');
    await save();
    check(writes.length === 1 && writes[0].sort === 4 && Object.keys(writes[0]).length === 2 &&
      JSON.stringify(writes[0].expected_values) === '{"sort":0}', '只改排序时必须仅发送新旧排序值');
    await edit.click();
    await dialog.getByText('GET ' + api.path, { exact: true }).waitFor();
    await dialog.locator('.ant-select-selection-item-remove').click();
    menuCodes = [];
    await save();
    check(writes.length === 2 && JSON.stringify(writes[1].api_ids) === '[]' &&
      JSON.stringify(writes[1].expected_values) === '{"api_ids":[83]}', '移除最后一个关联必须发送显式空数组和原集合');
    check(!legacyReads && await edit.count() === 0, '显式空权限必须清除原有按钮，不能请求旧接口');

    menuCodes = undefined;
    failLegacy = true;
    await tab.reload();
    await tab.getByText('操作权限加载失败，管理写操作已隐藏。').waitFor();
    await tab.getByRole('row').filter({ hasText: '菜单管理' }).waitFor();
    check(await edit.count() === 0, '旧权限接口失败后仍允许编辑');
    failLegacy = false;
    await tab.getByRole('button', { name: /^重\s*试$/ }).click();
    await edit.waitFor();
    check(legacyReads === 2, '旧权限接口应只在缺少按钮码时请求，失败后允许重试');
    menuCodes = codes;

    const initialCountReads = countReads;
    const countRequest = new Promise(resolve => { holdCount = resolve; });
    await tab.goto(origin + '/sys/notifications');
    await tab.getByRole('tab', { name: '我的通知（7 条未读）' }).waitFor();
    check(countReads === initialCountReads + 1, '通知中心没有收到预期的未读数请求');
    const staleCount = await countRequest;
    await tab.getByRole('button', { name: '全部已读' }).click();
    await tab.getByRole('tab', { name: '我的通知（0 条未读）' }).waitFor();
    await tab.locator('.ant-badge-count').waitFor({ state: 'hidden' });
    const received = tab.waitForEvent('requestfinished', { predicate: request => request === staleCount.request() });
    await staleCount.fulfill({ json: { code: 200, result: { list: [], total: 7, unread_count: 7 } } });
    await received;
    await tab.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    check(await tab.locator('.ant-badge-count').count() === 0, '全部已读后，角标被迟到的未读数覆盖');
    unread = 3;
    await tab.getByRole('button', { name: '刷新通知' }).click();
    await tab.getByRole('tab', { name: '我的通知（3 条未读）' }).waitFor();
    await tab.locator('.ant-badge-count[title="3"]').waitFor();
    check(countReads === initialCountReads + 1 && listReads === 3, '标记已读和刷新应复用列表中的未读数');
    failList = true;
    await tab.getByRole('button', { name: '全部已读' }).click();
    await tab.getByText('暂时无法加载数据', { exact: true }).waitFor();
    await tab.locator('.ant-badge-count').waitFor({ state: 'hidden' });
    check(countReads === initialCountReads + 2, '列表刷新失败时应单独读取未读数');
    failList = false;

    const badge = count => tab.locator('.ant-badge-count[title="' + count + '"]');
    const holdNotification = async countOnly => {
      const held = new Promise(resolve => {
        if (countOnly) holdCount = resolve;
        else holdList = resolve;
      });
      const sent = tab.waitForRequest(request => {
        const url = new URL(request.url());
        return url.pathname === '/v1/sys/notification/my' && url.searchParams.has('unread_count_only') === countOnly;
      });
      const trigger = countOnly ? tab.evaluate(async () => {
        const { queryClient } = await import('/src/utils/queryClient.ts');
        void queryClient.refetchQueries({ queryKey: ['notification-unread'] });
      }) : tab.getByRole('button', { name: '刷新通知' }).click();
      await Promise.all([sent, trigger]);
      return held;
    };
    const sendCount = (route, count) => route.fulfill({ json: { code: 200, result: { list: [], total: count, unread_count: count } } });
    const settle = () => tab.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    // 列表先发，轮询后发。无论谁先返回，都保留最近发起且成功的未读数。
    for (const [listCount, pollCount, pollFirst] of [[4, 5, true], [6, 7, false], [8, null, true]]) {
      const listRoute = await holdNotification(false);
      const pollRoute = await holdNotification(true);
      const finishList = async () => {
        await sendCount(listRoute, listCount);
        await tab.getByRole('tab', { name: '我的通知（' + listCount + ' 条未读）' }).waitFor();
        await settle();
      };
      const finishPoll = async () => {
        if (pollCount === null) {
          await pollRoute.fulfill({ json: { code: 503, msg: '未读数暂不可用', result: {} } });
          await tab.getByText('未读数暂不可用', { exact: true }).waitFor();
        } else {
          await sendCount(pollRoute, pollCount);
          await badge(pollCount).waitFor();
        }
      };
      if (pollFirst) { await finishPoll(); await finishList(); }
      else { await finishList(); await finishPoll(); }
      await badge(pollCount ?? listCount).waitFor();
    }
    unread = 9;
    const beforeFilter = listReads;
    await tab.getByRole('switch').click();
    await badge(9).waitFor();
    await tab.getByRole('switch').click();
    await tab.getByRole('tab', { name: '我的通知（8 条未读）' }).waitFor();
    await settle();
    check(listReads === beforeFilter + 1 && await badge(9).count() === 1, '恢复列表缓存时重复请求或回退了角标');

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

    const oldList = await holdNotification(false);
    const oldPoll = await holdNotification(true);
    unread = 12;
    const department = tab.getByRole('combobox', { name: '切换部门' });
    failDepartments = true;
    const beforeSelection = [menuReads, profileReads, countReads];
    await department.click();
    await tab.getByText('测试二部', { exact: true }).click();
    await tab.getByText('暂时无法加载数据', { exact: true }).waitFor();
    check([menuReads, profileReads, countReads].every((count, i) => count === beforeSelection[i]), '显式部门校验前已加载菜单、资料或未读数');
    failDepartments = false;
    await tab.getByRole('button', { name: '重新加载', exact: true }).click();
    await tab.locator('.department-switcher').getByText('测试二部').waitFor();
    await badge(12).waitFor();
    await Promise.all([sendCount(oldList, 10), sendCount(oldPoll, 11)]);
    await settle();
    check(await badge(12).count() === 1, '部门切换后角标被旧列表或轮询覆盖');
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
    return '菜单与按钮码合并、空权限、旧接口失败与重试、未读数刷新及迟到响应、菜单关联编辑、导出与部门切换均通过';
  } catch (error) {
    throw new Error(String(error) + '\n' + (await tab.locator('body').ariaSnapshot()).slice(-2400) + '\n' + unexpected.join(', '));
  } finally {
    await context.close();
  }
}
