// 独立 playwright-cli 会话，在当前 Vite 服务上用响应桩模拟租户重建。
// oxlint-disable-next-line no-unused-expressions -- playwright-cli 执行函数入口。
async page => {
  const origin = page.url().split('/').slice(0, 3).join('/');
  const original = '97839a4a-3940-4c0f-8296-3acd68300d02';
  const replacement = '00d2fa5e-4a95-4d5b-a8c6-424f42157ab6';
  const writes = [];
  let instance = original, deleted = false;
  await page.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ state: {
    token: 'tenant-fixture-access', refreshToken: 'tenant-fixture-refresh', expiresAt: Date.now() / 1000 + 3600,
    refreshExpiresAt: Date.now() / 1000 + 7200, sessionId: 'tenant-fixture-session',
  }, version: 0 })));
  await page.route('**/v1/**', async route => {
    const request = route.request(), path = request.url().split('?')[0].slice(origin.length);
    const send = (result, code = 200) => route.fulfill({ json: { code, result, msg: '租户响应桩' } });
    if (path === '/v1/sys/dept/my') return send({ list: [] });
    if (path === '/v1/sys/menu/my/perm-codes') return send({ codes: ['sys:tenant:delete', 'sys:tenant:lifecycle', 'sys:tenant:reset'] });
    if (path === '/v1/sys/menu/my') return send({ list: [{ id: 77, parent_id: 0, title: '租户管理', name: 'tenant_list', type: 2, path: '/tenant/list', component: 'tenant_list', visible: true, status: 1 }] });
    if (path === '/v1/sys/profile/') return send({ user: { id: 1, username: 'tenant-fixture', nickname: '租户回归', dept_id: 0, role_ids: [] } });
    if (path === '/v1/sys/tenant/list') return send(deleted ? { list: [], total: 0 } : { list: [{
      id: 7, slug: 'demo', domain: 'demo.example.test', instance_id: instance, status: 'active', admin_account_ready: true, created_at: 1,
    }], total: 1 });
    if (path === '/v1/sys/tenant/7' && request.method() === 'DELETE') {
      const body = request.postDataJSON();
      writes.push(body);
      if (body.instance_id !== instance) return send({}, 404);
      deleted = true;
      return send({});
    }
    return send({}, 403);
  });
  await page.goto(origin + '/tenant/list');
  const dialog = page.getByRole('dialog');
  const confirm = async () => {
    await page.getByRole('button', { name: /删\s*除/ }).click();
    await dialog.getByRole('textbox').fill('demo');
    await dialog.getByRole('button', { name: /确\s*定/ }).click();
  };
  await page.locator('[data-row-key="' + original + '"]').waitFor();
  instance = replacement;
  await confirm();
  await page.locator('[data-row-key="' + replacement + '"]').waitFor();
  if (deleted || writes.length !== 1 || writes[0].instance_id !== original) throw new Error('旧确认误操作新实例');
  await dialog.getByRole('button', { name: /取\s*消/ }).click();
  await dialog.waitFor({ state: 'hidden' });
  await confirm();
  await dialog.waitFor({ state: 'hidden' });
  if (!deleted || writes.length !== 2 || writes[1].instance_id !== replacement || writes.some(w => w.confirm_slug !== 'demo')) throw new Error('重新确认未绑定新实例');
  return '原实例拒绝删除，重新确认新实例后成功';
}
