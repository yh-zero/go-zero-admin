import assert from 'node:assert/strict';
import { text } from 'node:stream/consumers';

// 复用隔离演示栈已登录的管理员页面和临时部门账号。只读写本轮唯一编号的设备。
export async function checkDevice({ page, origin, admin, restricted, prefix }) {
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
  const previous = new URL(page.url());
  assert.equal(previous.origin, origin);
  const wait = { timeout: 8000 };
  const click = locator => locator.click(wait);
  const button = (root, name) => root.getByRole('button', { name });
  const dialog = page.getByRole('dialog');
  const save = button(dialog, /确\s*定/);
  const close = () => dialog.waitFor({ ...wait, state: 'hidden' });
  const asset = prefix + '-A';
  const other = prefix + '-B';
  const list = '/device/list?page=1&page_size=20&keyword=' + prefix;
  const row = page.getByRole('row').filter({ hasText: asset });
  const name = dialog.getByLabel('设备名称');
  const menu = page.getByRole('menuitem', { name: '设备管理' });
  async function submit(method, path, control, expected = 200) {
    const [response] = await Promise.all([
      page.waitForResponse(r => {
        const url = new URL(r.url());
        return url.origin === origin && url.pathname === '/v1/sys' + path && r.request().method() === method;
      }, wait),
      click(control),
    ]);
    assert.equal(response.status(), 200, method + ' ' + path);
    assert.equal((await response.json()).code, expected, method + ' ' + path + ' 业务码');
  }

  await submit('GET', '/device/list', menu);
  await page.waitForURL(origin + '/sys/device', wait);
  await click(button(page, '新增设备'));
  await dialog.getByLabel('资产编号').fill(asset, wait);
  await name.fill('设备初稿', wait);
  await submit('POST', '/device/create', save);
  await close();
  await row.getByText('设备初稿', { exact: true }).waitFor(wait);

  await admin('POST', '/device/create', { asset_code: other, name: '筛选外设备' });
  await admin('POST', '/device/create', { asset_code: asset, name: '重复编号' }, 409);
  const result = await admin('GET', list);
  assert.equal(result.total, 2);
  const initial = result.list.find(item => item.asset_code === asset);
  const control = result.list.find(item => item.asset_code === other);
  assert(initial?.id > 0 && control?.id > 0 && initial.id !== control.id);
  assert(initial.owner_id > 0 && initial.dept_id > 0 && initial.version === 1);
  const path = '/device/' + initial.id;
  const read = async () => (await admin('GET', path)).device;
  assert.deepEqual(await read(), initial);

  const denied = await restricted('GET', '/menu/my', undefined, 200, 2);
  assert(!denied.list.some(item => item.path === '/sys/device'));
  assert(!denied.perm_codes.some(code => code.startsWith('sys:device:')));
  await restricted('GET', list, undefined, 403, 2);
  await restricted('GET', path, undefined, 403, 2);
  await restricted('POST', '/device/create', { asset_code: prefix + '-C', name: '禁止新增' }, 403, 2);
  await restricted('PUT', path, { name: '禁止更新', version: 1 }, 403, 2);
  await restricted('DELETE', path + '/1', undefined, 403, 2);
  await restricted('POST', '/device/export', { keyword: asset }, 403, 2);
  assert.deepEqual(await read(), initial);

  await page.getByPlaceholder('资产编号或设备名称').fill(asset, wait);
  await submit('GET', '/device/list', button(page, /查\s*询/));
  await click(button(row, /详\s*情/));
  await dialog.getByText(asset, { exact: true }).waitFor(wait);
  await dialog.getByText('设备初稿', { exact: true }).waitFor(wait);
  await page.keyboard.press('Escape');
  await close();

  // 浏览器保留旧版本，另一位编辑者通过 HTTP 先保存。过期草稿只能显式重载。
  await click(button(row, /编\s*辑/));
  await name.fill('未保存草稿', wait);
  assert(await dialog.getByLabel('资产编号').isDisabled());
  await admin('PUT', path, { name: '已提交新版', version: 1 });
  await submit('PUT', path, save, 409);
  const reload = button(dialog, '重新加载设备');
  await reload.waitFor(wait);
  assert.equal(await name.inputValue(), '未保存草稿');
  assert(await save.isDisabled(), '冲突发生后仍能覆盖新版本');
  await submit('GET', path, reload);
  await reload.waitFor({ ...wait, state: 'hidden' });
  assert.equal(await name.inputValue(), '已提交新版');
  await name.fill('=1+1', wait);
  await submit('PUT', path, save);
  await close();
  await row.getByText('=1+1', { exact: true }).waitFor(wait);
  await admin('DELETE', path + '/1', undefined, 409);
  assert.deepEqual(await read(), { ...initial, name: '=1+1', version: 3 });

  const csv = await admin('POST', '/device/export', { keyword: asset });
  const lines = csv.replace(/^\uFEFF/, '').trimEnd().split(/\r?\n/);
  assert.deepEqual(lines, ['资产编号,名称,部门ID,归属人ID', `${asset},'=1+1,${initial.dept_id},${initial.owner_id}`]);
  const [download] = await Promise.all([page.waitForEvent('download', wait), click(button(page, '导出 CSV'))]);
  try {
    assert.equal(download.suggestedFilename(), 'devices.csv');
    const content = await text(await download.createReadStream());
    assert.equal(content.replace(/^\uFEFF/, ''), csv.replace(/^\uFEFF/, ''));
  } finally {
    await download.delete();
  }

  await click(button(row, /删\s*除/));
  await submit('DELETE', path + '/3', button(page.locator('.ant-popconfirm'), /确\s*定/));
  await row.waitFor({ ...wait, state: 'hidden' });
  await admin('GET', path, undefined, 404);
  await admin('POST', '/device/create', { asset_code: asset, name: '删除后复用' }, 409);
  await admin('DELETE', '/device/' + control.id + '/' + control.version);
  assert.equal((await admin('GET', list)).total, 0);
  await page.goto(previous.href, { ...wait, waitUntil: 'domcontentloaded' });
  await menu.waitFor(wait);
  console.log('设备示例通过，已验证菜单、增删改查、越权拒绝、冲突重载及安全 CSV 下载');
}
