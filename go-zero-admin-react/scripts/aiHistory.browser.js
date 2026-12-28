// 用真实工作台和隔离的接口样本核对游标、断流后的读取次数、草稿和只读历史。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext({ viewport: { width: 1500, height: 960 } });
  const tab = await context.newPage();
  const check = (ok, reason) => { if (!ok) throw new Error(reason); };
  const text = value => tab.getByText(value, { exact: true }).first();
  const ask = tab.getByPlaceholder('输入问题，向知识问答提问…');
  const errors = [], samples = [];
  const menus = [
    { id: 1, parent_id: 0, title: 'AI 应用', path: '/ai', name: 'ai', type: 1 },
    { id: 2, parent_id: 1, title: 'AI 工作台', path: '/ai/chat', name: 'ai_chat', type: 2 },
  ].map(item => ({ ...item, component: item.name, status: 1, visible: true, sort: item.id, api_ids: [] }));
  const app = { id: 15, name: '知识问答', version: 1, platform: 'dify', kind: 'chat', fields: [], synced: true };
  const workflow = { ...app, id: 16, name: '摘要工作流', kind: 'workflow', fields: [
    { name: 'query', label: '摘要内容', type: 'paragraph', required: true },
    { name: 'size', label: '篇幅', type: 'number', required: true },
    { name: 'note', label: '附注', type: 'text', default: '可选附注' },
  ] };
  const thread = { id: 220, app_id: 15, app_version: 1, updated_at: 1710033200, title: '会话220' };
  const entry = id => ({
    id, request_id: '33000000-0000-4000-8000-' + String(id).padStart(12, '0'), thread_id: thread.id,
    question: '问题' + id, answer: '回答' + id, sources: [], status: 'succeeded', tokens: null, created_at: thread.updated_at,
  });
  let apps = [app, workflow], total = 220, saved, failure, workspaceFailure, posts = 0;
  let reads = [];
  tab.setDefaultTimeout(12000);
  tab.on('pageerror', error => errors.push(error.name));
  tab.on('console', event => {
    if (/same key|Maximum update depth|Cannot update a component/i.test(event.text())) errors.push('重复行或状态更新异常');
  });
  try {
    await context.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ version: 0, state: {
      token: 'fixture-access', refreshToken: 'fixture-refresh', sessionId: 'history-fixture',
      expiresAt: Date.now() / 1000 + 3600, refreshExpiresAt: Date.now() / 1000 + 7200,
    } })));
    await context.route('**/*', route => {
      const request = route.request(), url = new URL(request.url()), path = url.pathname;
      if (url.origin !== origin) return route.abort();
      if (!path.startsWith('/v1/')) return route.continue();
      const send = (result, code = 200) => route.fulfill({ json: { code, msg: code === 200 ? '' : '模拟历史读取失败 ' + code, result } });
      switch (path) {
        case '/v1/sys/menu/my': return send({ list: menus, perm_codes: ['ai:chat:use'] });
        case '/v1/sys/profile/': return send({ user: { id: 6, username: '示例用户' } });
        case '/v1/sys/dept/my': return send({ list: [] });
        case '/v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
        case '/v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
        case '/v1/sys/ai/workspace': return send({ list: apps }, workspaceFailure);
        case '/v1/sys/ai/threads':
        case '/v1/sys/ai/threads/220': {
          const messages = path.endsWith('/220');
          const before = Number(url.searchParams.get('before_id'));
          const time = Number(url.searchParams.get('before_updated_at'));
          reads.push({ messages, before });
          if (Number(url.searchParams.get('page')) > 1 || (before && !messages && time !== thread.updated_at)
            || (messages && time) || url.searchParams.get('page_size') !== '20') errors.push('游标或页长不正确');
          if (messages && failure) return send({}, failure);
          const end = before ? before - 1 : messages ? total : 220;
          const list = Array.from({ length: Math.min(end, 20) }, (_, i) => {
            const id = end - i;
            if (messages) return saved?.id === id ? saved : entry(id);
            return { ...thread, id, title: '会话' + id };
          });
          return send({ list: messages ? list.reverse() : list, thread: messages ? thread : undefined,
            total: messages ? total : 220, has_more: end > 20 });
        }
        case '/v1/sys/ai/messages/stream': {
          posts++;
          const body = request.postDataJSON();
          saved = { ...entry(++total), request_id: body.request_id, question: body.question, answer: '已确认回答' };
          const frame = (event, data) => 'event: ' + event + '\ndata: ' + JSON.stringify(data) + '\n\n';
          return route.fulfill({ contentType: 'text/event-stream', body:
            frame('meta', { thread_id: thread.id, request_id: body.request_id }) + frame('done', { message: saved }) });
        }
        default: errors.push('未登记的接口'); return send({}, 400);
      }
    });
    async function openThread() {
      total = 220;
      posts = 0;
      saved = undefined;
      await tab.goto(origin + '/ai/chat');
      await text(thread.title).click();
      await text('回答220').waitFor();
    }
    await tab.goto(origin + '/ai/chat');
    await text(thread.title).waitFor();
    const starter = text('总结提炼');
    await starter.click();
    await tab.waitForFunction(() => document.activeElement?.matches('textarea:focus'));
    await starter.waitFor({ state: 'hidden' });
    const draft = await ask.inputValue();
    check(draft.includes('总结'), '快捷提问应填入对应草稿');
    await tab.getByRole('button', { name: '收起会话栏' }).click();
    check(!await text(thread.title).isVisible(), '收起会话栏后应让出阅读空间');
    await tab.getByRole('button', { name: '展开会话栏' }).click();
    check(await text(thread.title).isVisible() && await ask.inputValue() === draft && reads.length === 1,
      '展开会话栏保留草稿且不重复请求历史');
    await tab.setViewportSize({ width: 390, height: 844 });
    await tab.getByRole('button', { name: '我的对话' }).waitFor();
    const sendButton = tab.getByRole('button', { name: '发送', exact: true });
    check(await sendButton.evaluate(button => {
      const rect = button.getBoundingClientRect();
      const form = button.form.getBoundingClientRect();
      return rect.width > 0 && rect.right <= form.right && rect.right <= innerWidth && rect.bottom <= innerHeight;
    }), '手机发送按钮应完整显示在输入框内');
    check(!await tab.locator('input[type=file]').isVisible(), '附件只保留一个入口');
    const chooser = tab.waitForEvent('filechooser');
    await tab.getByRole('button', { name: '插入文本附件' }).click();
    await (await chooser).setFiles([]);
    check(await ask.inputValue() === draft && posts === 0, '取消选择附件保留草稿，快捷提问和切换布局不自动发送');
    await tab.setViewportSize({ width: 1500, height: 960 });
    for (const pages of [1, 5, 10]) {
      await openThread();
      // 另一标签页在读完首页后新增一条，下一页必须仍然以原首条消息为边界。
      total++;
      for (let i = 2; i <= pages; i++) {
        await text('更多会话').click();
        await text('会话' + (221 - i * 20)).waitFor();
        await text('查看更早的消息').click();
        await text('回答' + (221 - i * 20)).waitFor();
      }
      check(await tab.locator('article').count() === pages * 20, '并发追加后应连续读取历史且不重复');
      await ask.fill('验证首屏刷新');
      reads = [];
      posts = 0;
      await ask.press('Enter');
      await text('已确认回答').waitFor();
      await text('回答221').waitFor();
      await tab.waitForFunction(() => !!document.querySelector('textarea:not([disabled])'));
      check(posts === 1 && reads.length === 2 && reads.every(item => !item.before) &&
        reads.filter(item => item.messages).length === 1, '一次提交只能各刷新一次最新会话和最新消息');
      check(await tab.locator('article').count() === pages * 20 + 2, '首屏合并不应丢失早期消息或跨标签页新增的消息');
      samples.push({ pages, posts, gets: reads.length });
      await text('查看更早的消息').click();
      await text('回答' + (201 - pages * 20)).waitFor();
    }
    await openThread();
    failure = 503;
    await ask.fill('验证临时错误');
    await ask.press('Enter');
    await text('暂时无法加载数据').waitFor();
    check(await text('已确认回答').isVisible() && await text('回答220').isVisible() && await ask.isDisabled(),
      '刷新失败应保留成功终帧与历史，恢复前禁止继续提交');
    failure = undefined;
    await text('重新加载').click();
    await text('查看更早的消息').waitFor();
    await ask.fill('不再可见的草稿');
    failure = 503;
    await text('查看更早的消息').click();
    await text('暂时无法加载数据').waitFor();
    check(await text('已确认回答').isVisible(), '更早一页失败时已有内容应保留');
    failure = 403;
    await text('重新加载').click();
    await tab.locator('article').first().waitFor({ state: 'detached' });
    check(posts === 1 && !await ask.count(), '拒绝读取后不展示消息和输入，不重放');
    failure = 503;
    await text('重新加载').click();
    await tab.locator('.query-error').getByText('模拟历史读取失败 503').waitFor();
    check(!await tab.locator('article').count() && !await ask.count(), '撤权后遭遇临时失败不能恢复旧内容');
    failure = undefined;
    await text('重新加载').click();
    await ask.waitFor();
    check(await ask.inputValue() === '', '恢复访问后不能带回撤权前的草稿');
    await text(workflow.name).click();
    await tab.getByLabel('摘要内容').fill('待整理的记录');
    await tab.getByLabel('篇幅').fill('0');
    await tab.getByLabel('附注').fill('');
    await text(app.name).click();
    await ask.waitFor();
    await text(workflow.name).click();
    check(await tab.getByLabel('摘要内容').inputValue() === '待整理的记录' &&
      await tab.getByLabel('篇幅').inputValue() === '0' && await tab.getByLabel('附注').inputValue() === '',
    '恢复工作流草稿时保留零值和主动清空的默认值');
    workflow.version++;
    await tab.getByRole('button', { name: '刷新应用' }).click();
    await tab.waitForFunction(() => document.querySelector('textarea')?.value === '');
    check(await tab.getByLabel('附注').inputValue() === '可选附注', '换版后不带入旧参数');
    await tab.getByLabel('摘要内容').fill('仅限撤权前使用');
    workspaceFailure = 403;
    await tab.getByRole('button', { name: '刷新应用' }).click();
    await tab.locator('.query-error').getByText('模拟历史读取失败 403').waitFor();
    workspaceFailure = undefined;
    await text('重新加载').click();
    await tab.getByLabel('摘要内容').waitFor();
    check(await tab.getByLabel('摘要内容').inputValue() === '', '撤销工作台权限后不能恢复动态表单草稿');
    apps = [];
    await openThread();
    await text('当前应用暂不可用，此会话仅供查看。').waitFor();
    check(!await ask.count() && await text('最近会话').isVisible(), '只停用连接时仍可查看历史和侧栏');
    apps = [app];
    await tab.getByRole('button', { name: '刷新应用' }).click();
    await ask.waitFor();
    check(posts === 0 && !errors.length, errors.join('，') || '切换状态不应发送');
    await text('新建对话').click();
    await text('今天想了解什么？').waitFor();
    reads = [];
    total = 0;
    failure = 503;
    await ask.fill('验证首次发送');
    await ask.press('Enter');
    await text('暂时无法加载数据').waitFor();
    check(await text('已确认回答').isVisible() && posts === 1 && reads.length === 2 &&
      reads.filter(item => item.messages).length === 1, '新会话首次加载失败时保留回答，不重复查询');
    failure = undefined;
    await text('重新加载').click();
    await tab.waitForFunction(() => !!document.querySelector('textarea:not([disabled])'));
    check(await tab.locator('article').count() === 1 && posts === 1 && reads.length === 3 && !errors.length,
      errors.join('，') || '重试只读一次历史，成功终帧不能重复显示');
    return samples;
  } finally { await context.close(); }
}
