// 用独立 playwright-cli 会话打开本地 Vite，再通过 run-code --filename 执行。
// oxlint-disable-next-line no-unused-expressions -- playwright-cli 执行函数入口。
async page => {
  const origin = page.url().split('/').slice(0, 3).join('/');
  const records = [{ dept_id: 318 }, { dept_id: 0 }, { dept_id: null }, {}].map((dept, index) => ({
    id: index + 1, user_id: 7, username: 'audit-fixture', ...dept,
    module: 'sys/user', action: 'post', method: 'POST', path: '/v1/sys/user',
    result: index === 1 ? 2 : 1, error_msg: index === 1 ? '操作失败' : '',
    ip: '127.0.0.1', user_agent: 'test', duration_ms: 5, created_at: 1700000000,
  }));
  await page.addInitScript(() => localStorage.setItem('go-zero-auth', JSON.stringify({ state: {
    token: 'audit-fixture-access', refreshToken: 'audit-fixture-refresh', expiresAt: Date.now() / 1000 + 3600,
    refreshExpiresAt: Date.now() / 1000 + 7200, sessionId: 'audit-fixture-session',
  }, version: 0 })));
  await page.route('**/v1/**', route => {
    const path = route.request().url().split('?')[0].slice(origin.length);
    const send = (result, code = 200) => route.fulfill({ json: { code, result, msg: '审计响应桩' } });
    if (path === '/v1/sys/dept/my') return send({ list: [] });
    if (path === '/v1/sys/menu/my/perm-codes') return send({ codes: [] });
    if (path === '/v1/sys/menu/my') return send({ list: [{ id: 77, parent_id: 0, title: '审计日志', name: 'audit', type: 2, path: '/sys/audit', component: 'audit', visible: true, status: 1 }] });
    if (path === '/v1/sys/profile/') return send({ user: { id: 7, username: 'audit-fixture', nickname: '审计回归', dept_id: 9, role_ids: [] } });
    if (path === '/v1/sys/audit/list') return send({ list: records, total: records.length });
    return send({}, 403);
  });
  await page.goto(origin + '/sys/audit');
  const dialog = page.getByRole('dialog');
  for (const [index, expected] of ['318', '无部门', '未记录', '未记录'].entries()) {
    const row = page.locator('[data-row-key="' + records[index].id + '"]');
    await row.getByRole('button', { name: /详\s*情/ }).click();
    const dept = dialog.getByRole('row').filter({ hasText: '操作部门 ID' });
    await dept.getByText(expected, { exact: true }).waitFor();
    if (records[index].error_msg) await dialog.getByText(records[index].error_msg, { exact: true }).waitFor();
    await dialog.getByRole('button', { name: /关\s*闭/ }).last().click();
    await dialog.waitFor({ state: 'hidden' });
  }
  return '审计详情正确区分部门 ID、无部门、空值和字段缺省';
}
