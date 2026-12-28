// 本地浏览器样本。仅允许当前页面静态资源，其余请求全部由本脚本响应。
// oxlint-disable-next-line no-unused-expressions -- Playwright CLI 执行此函数。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext({ viewport: { width: 1420, height: 920 } });
  const tab = await context.newPage();
  tab.setDefaultTimeout(10000);
  const writes = [], failures = [], apps = [];
  const check = (ok, error) => { if (!ok) throw new Error(error); };
  const base = 'http://api.example.test/v1';
  const allowedBases = [base];
  const publicBase = 'https://summary.example.test/v1';
  const { promise: testing, resolve: finishTest } = Promise.withResolvers();
  let probes = 0;
  const connections = [
    { id: 0, version: 0, base_url: 'https://static.example.test/v1', name: '只读平台', protocol: 'dify', platform: 'dify', enabled: true },
    { id: 8, version: 4, base_url: base, name: '文档平台', protocol: 'auto', platform: 'ragflow', enabled: true },
    { id: 10, version: 2, base_url: base, name: '空闲平台', protocol: 'dify', platform: 'dify', enabled: false },
    { id: 11, version: 1, base_url: base + '/retired', name: '已撤销平台', protocol: 'dify', platform: 'dify', enabled: true },
  ];
  const fields = [
    { name: 'query', label: '摘要内容', type: 'paragraph', required: false, max_length: 50 },
    { name: 'region', label: '区域', type: 'text', required: true },
    { name: 'tone', label: '语气', type: 'select', options: ['简洁', '正式'], default: '简洁', required: true },
    { name: 'size', label: '篇幅', type: 'number', required: true, default: '0' },
  ];
  const menus = [['ai', 'AI 应用', '/ai'], ['ai_apps', '应用管理', '/ai/apps'], ['ai_chat', 'AI 工作台', '/ai/chat']]
    .map(([name, title, path], index) => ({ name, title, path, id: index + 1, parent_id: index ? 1 : 0,
      component: name, type: index ? 2 : 1, visible: true, status: 1, sort: index, api_ids: [] }));
  let userRequest, connectionReads = 0, stale = false, editable = true;
  let protocolConflict = false, createFailure = 0, enableConflict = false;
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
          case '/v1/sys/menu/my': return send({ list: menus, perm_codes: ['ai:chat:use', 'ai:app:list', 'ai:app:save', 'ai:app:grant', 'ai:app:delete', 'ai:app:test'] });
          case '/v1/sys/dept/my': return send({ list: [] });
          case '/v1/sys/profile/': return send({ user: { id: 2, username: '示例', is_super_admin: true } });
          case '/v1/sys/notification/my': return send({ list: [], total: 0, unread_count: 0 });
          case '/v1/sys/auth/security-events': return send({ list: [], total: 0, abnormal_count: 0 });
          case '/v1/sys/ai/apps': return send({ list: apps, total: apps.length });
          case '/v1/sys/ai/options': return send({ roles: [{ id: 7, name: '财务人员' }],
            connections: connections.filter(c => !c.id || (editable && c.enabled && c.protocol !== 'auto' &&
              (allowedBases.includes(c.base_url) || c.base_url === publicBase))) });
          case '/v1/sys/ai/connections':
            connectionReads++;
            return send({ editable, allowed_bases: allowedBases, list: connections });
          case '/v1/sys/ai/resources': {
            const name = url.searchParams.get('connection_name'), kind = url.searchParams.get('kind');
            const connection = connections.find(c => c.name === name);
            if (name === '摘要平台' && !kind) return send({ list: [{ id: '', name: '会议纪要', kind: 'workflow', fields }],
              protocol: 'dify', has_more: false, connection_id: connection.id, connection_version: connection.version });
            if (name === '文档平台') {
              const pageNo = Number(url.searchParams.get('page'));
              if (url.searchParams.get('page_size') !== '20') failures.push('资源页大小');
              return send({ list: [{ id: 'kb_' + pageNo, kind, name: kind === 'chat' ? '文档问答' : '资料库' + pageNo, fields: [] }],
                protocol: kind === 'chat' ? 'v1' : 'auto', has_more: pageNo === 1,
                connection_id: stale ? 99 : connection.id, connection_version: connection.version });
            }
            break;
          }
          case '/v1/sys/ai/workspace':
            return send({ list: apps.filter(app => app.enabled).map(app => ({ id: app.id, name: app.name, version: app.version,
              platform: app.platform, kind: app.kind, synced: app.synced, input_remaining: 3,
              fields: app.fields.filter(f => !app.constants[f.name]) })) });
          case '/v1/sys/ai/threads': return send({ list: [], total: 0 });
        }
      } else {
        const { api_key, ...body } = request.postDataJSON() ?? {};
        if (path === '/v1/sys/ai/connections' && body.test_only === true) {
          probes++;
          if (request.method() !== 'POST' || body.name !== '' || body.enabled !== false || !api_key ||
            body.platform !== 'dify' || body.protocol !== 'dify' || body.base_url !== (probes === 1 ? base : publicBase)) {
            failures.push('测试连接请求与契约不符');
          }
          if (probes === 2) return send({}, 503, '上游拒绝访问，请核对密钥');
          return probes === 3 ? testing.then(() => send({})) : send({});
        }
        writes.push({ path, body, hasKey: !!api_key, version: url.searchParams.get('version') });
        if (path === '/v1/sys/ai/connections') {
          connections.push({ ...body, version: 1, id: 9 });
          return send({});
        }
        const edit = connections.find(c => path === '/v1/sys/ai/connections/' + c.id);
        if (edit) {
          if (protocolConflict) {
            protocolConflict = false;
            edit.version++;
            return send({}, 409, '连接已变更');
          }
          if (request.method() === 'DELETE' && apps.some(app => app.connection_name === edit.name)) return send({}, 409, '仍有关联应用');
          if (request.method() === 'DELETE') connections.splice(connections.indexOf(edit), 1);
          else Object.assign(edit, body, { version: edit.version + 1 });
          return send({});
        }
        if (path === '/v1/sys/ai/apps') {
          if (createFailure) {
            const code = createFailure;
            createFailure = 0;
            if (code === 409) connections.find(c => c.name === body.connection_name).version++;
            return send({}, code, code === 409 ? '连接已变更' : '请求超时');
          }
          const id = apps.length + 21;
          apps.push({ ...body, id, role_ids: [], version: 1, platform: body.external_id ? 'ragflow' : 'dify',
            fields: body.sync_fields ? fields : [], constants: body.constants ?? {}, synced: !!body.sync_fields });
          return send({ id });
        }
        if (path === '/v1/sys/ai/apps/21/test' && body.diagnose) return send({
          enabled: true, protocol: 'dify', connection: 'ok', schema: 'current', granted: true,
          member_checked: false, menu: false, workspace: false, stream: false, visible: false,
        });
        const app = apps.find(item => path === '/v1/sys/ai/apps/' + item.id || path === '/v1/sys/ai/apps/' + item.id + '/roles');
        if (app) {
          if (body.version !== app.version) failures.push('应用版本');
          if (body.role_ids && app.platform === 'ragflow') return send({}, 409, '授权冲突');
          if (enableConflict && body.enabled) return send({}, 409, '启用冲突');
          Object.assign(app, body, { version: app.version + 1 });
          return send({ id: app.id });
        }
        if (path === '/v1/sys/ai/messages/stream') {
          userRequest = body;
          return send({}, 400, '样本拒绝请求');
        }
      }
      failures.push(path);
      return send({}, 400, '未登记接口');
    });
    const text = value => tab.getByText(value, { exact: true }).first();
    const button = name => tab.getByRole('button', { name, exact: true }).last();
    const dialog = tab.getByRole('dialog').last();
    const row = name => tab.getByRole('row').filter({ hasText: name }).first();
    const choose = async (select, option) => {
      await select.click();
      await tab.locator('.ant-select-item-option').filter({ hasText: option }).click();
      await tab.keyboard.press('Escape');
    };
    const confirm = () => tab.locator('.ant-popconfirm').getByRole('button', { name: /确\s*定/ }).last().click();
    await tab.goto(origin + '/ai/apps');
    await text('接入第一个 AI 应用').waitFor();
    check(!connectionReads, '未打开向导或平台连接时不应加载连接配置');
    check((await text('查看部署指南').locator('..').getAttribute('href'))?.includes('ai_document/dev-guide.md'), '部署指南入口');
    await text('已有平台，开始接入').click();
    const options = tab.locator('.ant-select-item-option');
    await dialog.locator('.ant-select').click();
    await options.filter({ hasText: '文档平台' }).waitFor();
    check(await options.count() === 2 && await options.filter({ hasText: '只读平台' }).count() === 1,
      '向导应保留静态连接和允许的 auto 连接，排除已停用和地址已撤销的动态连接');
    await options.filter({ hasText: '只读平台' }).click();
    await text('新增连接').click();
    const address = dialog.getByLabel('API 地址');
    const test = dialog.getByRole('button', { name: /测试连接/ });
    const key = dialog.locator('input[type=password]');
    await address.click();
    await options.filter({ hasText: base }).click();
    await key.fill('fixture-only-not-a-key');
    await test.click();
    await dialog.getByText('连接测试成功').waitFor();
    check(probes === 1 && !writes.length, '未填写名称也可测试预设 HTTP 地址，测试不能保存');
    await address.fill(base + '/retired');
    check(!await key.inputValue() && !await dialog.getByText('连接测试成功').count(), '改地址须清除密钥和旧测试结果');
    await dialog.getByPlaceholder('例如 财务助手').fill('摘要平台');
    await key.fill('fixture-only-not-a-key');
    await test.click();
    await dialog.getByText('HTTP 和内网地址需先加入允许列表').waitFor();
    await button('保存连接').click();
    check(probes === 1 && !writes.length, '非预设 HTTP 地址不能提交测试或保存');
    await address.fill(publicBase);
    await key.fill('invalid value');
    await button('保存连接').click();
    await text('密钥仅支持可见 ASCII 字符，不能含空格，最多 2048 字').waitFor();
    check(probes === 1 && !writes.length, '无效密钥不能提交');
    await key.fill('fixture-rejected-not-a-key');
    await test.click();
    await dialog.getByText('连接测试失败').waitFor();
    await dialog.getByText('上游拒绝访问，请核对密钥').waitFor();
    check(probes === 2 && !writes.length, '测试失败不得保存或自动重试');
    await key.fill('fixture-only-not-a-key');
    await Promise.all([tab.waitForRequest(r => r.method() === 'POST' && r.url().endsWith('/sys/ai/connections')), test.click()]);
    await test.evaluate(button => button.click());
    check(await button('保存连接').isDisabled(), '测试期间不能并发保存');
    finishTest();
    await dialog.getByText('连接测试成功').waitFor();
    check(probes === 3 && !writes.length, '重复点击只能测试一次，成功后仍需手动保存');
    await button('保存连接').click();
    await text('Dify · 摘要平台').waitFor();
    check(probes === 3 && writes.length === 1 && writes[0].hasKey && writes[0].body.name === '摘要平台' &&
      writes[0].body.base_url === publicBase && writes[0].body.platform === 'dify' &&
      writes[0].body.protocol === 'dify' && writes[0].body.enabled, '新连接应保留默认平台、协议和启用状态且仅提交一次');
    check(await tab.evaluate(() => !JSON.stringify([localStorage, sessionStorage]).includes('fixture-only-not-a-key')), '密钥不得持久化');
    await text('下一步').click();
    await text('会议纪要').waitFor();
    await text('下一步').click();
    await dialog.getByLabel('区域').fill('甲'.repeat(15998));
    await text('完成接入').click();
    await text('请缩短固定值，为其余必填或带默认值的参数至少预留 3 字').waitFor();
    check(writes.length === 1, '固定值挤占必填项时不能创建');
    await dialog.getByLabel('区域').fill('华东');
    check(!await text('摘要内容').count(), '工作流 query 不可设置为常量');
    await choose(dialog.locator('.ant-select').last(), '财务人员');
    await text('完成接入').click();
    await row('会议纪要').getByText('已启用').waitFor();
    const [create, grant, enable] = writes.slice(1);
    check(writes.length === 4 && create.body.enabled === false && create.body.constants.region === '华东'
      && create.body.connection_id === 9 && create.body.connection_version === 1
      && create.body.sync_fields && grant.body.role_ids[0] === 7 && grant.body.version === 1
      && enable.body.version === 2 && enable.body.enabled && enable.body.connection_id === 9 && enable.body.connection_version === 1
      && !('constants' in enable.body), '创建、授权、启用顺序与常量');
    await text('检查接入结果').click();
    await text('与上游一致').waitFor();
    await text('需要用户查询权限才能选择成员。').waitFor();
    await text('前往工作台试用').click();
    await tab.waitForURL(origin + '/ai/chat?app_id=21');
    await tab.getByText(/首问还会用于生成会话标题/).waitFor();
    check(!userRequest, '前往试用不应自动发送');
    await button('运行工作流').click();
    await text('请填写摘要内容').waitFor();
    check(!userRequest && !await text('区域').count(), '缺少必填项不发送，常量不外露');
    await tab.getByLabel('摘要内容').fill('例会');
    await tab.getByLabel('篇幅').fill('0x10');
    await button('运行工作流').click();
    await text('请输入有效数字').waitFor();
    await tab.getByLabel('篇幅').fill('10');
    await button('运行工作流').click();
    await text('参数最多 32 项，含默认值合计不能超过 3 字').waitFor();
    check(!userRequest, '超过剩余参数额度不应发送');
    await tab.getByLabel('篇幅').fill('0');
    await button('运行工作流').click();
    await text('样本拒绝请求').waitFor();
    check(userRequest.question === '例会' && userRequest.inputs.size === '0' && userRequest.inputs.tone === '简洁' &&
      !('query' in userRequest.inputs) && !('region' in userRequest.inputs), '参数必须区分 query、固定值和用户填写项');
    check(userRequest.app_version === 3, '发送时应携带当前工作流版本');
    apps[0].version++;
    await button('刷新应用').click();
    await tab.waitForFunction(() => document.querySelector('textarea')?.value === '');
    check(writes.filter(w => w.path.endsWith('/messages/stream')).length === 1, '换版后应清空原输入且不重放');
    await tab.goto(origin + '/ai/apps');
    await row('会议纪要').getByText(/编\s*辑/).click();
    await text('重新识别参数').click();
    await text('已识别 4 项参数').waitFor();
    await dialog.getByLabel('区域').fill('');
    await dialog.getByRole('button', { name: /保\s*存/ }).click();
    await dialog.waitFor({ state: 'hidden' });
    check(writes.at(-1).body.sync_fields && !Object.keys(writes.at(-1).body.constants).length, '重新识别表单后可显式清空常量');
    check(writes.at(-1).body.connection_id === 9 && writes.at(-1).body.connection_version === 1, '同步表单必须提交发现时的连接版本');
    stale = true;
    await text('接入应用').click();
    await dialog.locator('.ant-select').click();
    await tab.locator('.ant-select-item-option').filter({ hasText: '文档平台' }).click();
    await text('下一步').click();
    await text('连接已变更，请刷新连接后重新发现资源。').waitFor();
    await text('文档问答').click();
    check(!await button('确认协议并继续').isEnabled(), '同名重建的连接不可继续绑定');
    stale = false;
    await button('刷新连接').click();
    await button('重新发现资源').click();
    await text('检测到协议 v1，请确认并保存').waitFor();
    await text('文档问答').click();
    const beforeConfirm = writes.length;
    protocolConflict = true;
    await button('确认协议并继续').click();
    await button('重新发现资源').click();
    await text('检测到协议 v1，请确认并保存').waitFor();
    check(writes.length === beforeConfirm + 1 && writes.at(-1).body.version === 4
      && !await button('确认协议并继续').isEnabled(), '协议确认冲突后须刷新连接，重新选择资源且不重放写入');
    await text('数据集').click();
    await text('资料库1').waitFor();
    await text('下一页').click();
    await text('资料库2').click();
    await text('legacy').click();
    await text('确认协议并继续').click();
    await choose(dialog.locator('.ant-select').last(), '财务人员');
    await text('完成接入').click();
    await text('查看应用').waitFor();
    const [protocol, retrieval, failedGrant] = writes.slice(-3);
    check(protocol.body.protocol === 'legacy' && protocol.body.version === 5 && !protocol.hasKey
      && retrieval.body.connection_id === 8 && retrieval.body.connection_version === 6
      && retrieval.body.external_id === 'kb_2' && retrieval.body.kind === 'retrieval' && !retrieval.body.enabled
      && failedGrant.path.endsWith('/roles') && !apps.at(-1).enabled, '协议确认后接入数据集，授权失败不得自动启用或重放');
    await text('查看应用').click();
    await text('平台连接').click();
    await row('只读平台').getByText('配置文件 · 只读').waitFor();
    await row('已撤销平台').getByText('已启用').waitFor();
    check(!await row('只读平台').getByRole('button').count(), '静态配置不能修改');
    const platform = row('摘要平台');
    await platform.getByRole('button', { name: /停\s*用/ }).click();
    await confirm();
    await platform.getByText('已停用').waitFor();
    check(writes.at(-1).body.version === 1 && !writes.at(-1).hasKey, '启停不能覆盖已保存的密钥');
    await text('已接入应用').click();
    await row('会议纪要').getByRole('button', { name: /更多操作/ }).click();
    await text('停用').click();
    await confirm();
    await row('会议纪要').getByText('已停用').waitFor();
    check(!('constants' in writes.at(-1).body) && !writes.at(-1).body.enabled, '连接已停用时允许单独停用应用');
    await text('平台连接').click();
    await platform.getByRole('button', { name: /启\s*用/ }).click();
    await confirm();
    await platform.getByText('已启用').waitFor();
    await platform.getByText(/编\s*辑/).click();
    check(!await key.inputValue(), '更换密钥时不能回显原值');
    await key.fill('fixture-rotated-not-a-key');
    await dialog.getByText(/已同步的表单和固定值会清空.*重新识别参数并填写固定值/).waitFor();
    await button('保存连接').click();
    await text('请先确认变更影响').waitFor();
    await text('我已确认对关联应用的影响').click();
    await button('保存连接').click();
    await dialog.waitFor({ state: 'hidden' });
    check(writes.at(-1).hasKey && writes.at(-1).body.version === 3, '换密钥只提交明确填写的新值');
    await platform.getByRole('button', { name: /删\s*除/ }).click();
    await confirm();
    await text('仍有关联应用').waitFor();
    check(writes.at(-1).version === '4' && await platform.isVisible(), '冲突时保留关联应用的连接');
    const idle = row('空闲平台');
    await idle.getByRole('button', { name: /删\s*除/ }).click();
    await confirm();
    await idle.waitFor({ state: 'hidden' });
    check(writes.at(-1).version === '2', '删除连接应携带原版本');
    // 清空预设地址后，仍可新增连接并选择已保存的公网 HTTPS 连接。
    allowedBases.length = 0;
    await tab.goto(origin + '/ai/apps');
    const startSummary = async () => {
      await text('接入应用').click();
      await dialog.getByText('新增连接').waitFor();
      await dialog.locator('.ant-select').click();
      await options.filter({ hasText: '摘要平台' }).click();
      await button('下一步').click();
      await dialog.getByText('会议纪要').waitFor();
      await button('下一步').click();
    };
    await startSummary();
    await dialog.getByLabel('应用名称').fill('周会摘要');
    await dialog.getByLabel('区域').fill('华南');
    await choose(dialog.locator('.ant-select').last(), '财务人员');
    await dialog.getByRole('switch').click();
    const beforeCreate = writes.length;
    createFailure = 409;
    await button('完成接入').click();
    await button('重新发现资源').click();
    await dialog.getByText('会议纪要').waitFor();
    await button('下一步').click();
    check(await dialog.getByLabel('应用名称').inputValue() === '周会摘要' && !await dialog.getByRole('switch').isChecked(),
      '重新发现后保留自定义名称和启用选择');
    check(!await dialog.getByLabel('区域').inputValue() && !await dialog.getByText('财务人员').count(),
      '连接变化不得把旧固定值或授权带到新目标');
    await button('完成接入').click();
    await row('周会摘要').getByText('已停用').waitFor();
    check(writes.length === beforeCreate + 2 && writes[beforeCreate].body.connection_version === 4
      && writes.at(-1).body.connection_version === 5 && !Object.keys(writes.at(-1).body.constants).length,
      '仅在用户重新发现并确认后用新版本创建，不能重放旧授权');
    await startSummary();
    createFailure = 504;
    await button('完成接入').click();
    await text('创建结果未确认，请在应用列表核对，避免重复接入。').waitFor();
    check(writes.length === beforeCreate + 3 && !await button('重新发现资源').count() && !await button('完成接入').count(),
      '超时后必须核对创建结果，不能重放写入');
    await button('查看应用').click();
    await startSummary();
    await dialog.getByLabel('应用名称').fill('启用时冲突');
    enableConflict = true;
    const beforeEnable = writes.length;
    await button('完成接入').click();
    await text('应用已创建，启用冲突。请在应用列表核对连接和状态。').waitFor();
    check(writes.length === beforeEnable + 2 && writes.at(-1).body.enabled && !apps.at(-1).enabled
      && !await button('重新发现资源').count() && !await button('完成接入').count(), '启用冲突不能再创建应用');
    await button('查看应用').click();
    editable = false;
    await tab.goto(origin + '/ai/apps');
    await text('接入应用').click();
    await dialog.locator('.ant-select').click();
    await options.filter({ hasText: '只读平台' }).waitFor();
    check(await options.count() === 1 && !await dialog.getByText('新增连接').count(), '未配置动态连接时应只保留静态连接');
    check(probes === 3, '后续接入不能重放连接测试');
    check(!failures.length, failures.join(', '));
    return '连接、资源发现、Dify 参数、授权、启用及部分失败回归通过';
  } finally { finishTest(); await context.close(); }
}
