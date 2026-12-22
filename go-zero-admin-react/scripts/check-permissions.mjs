import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { requiredWritePermission } from '../src/utils/permissions.ts';
import { printReport, routeKey, withClient } from './inspect-client.mjs';

const backend = '../go-zero-admin/';

// 只解析初始化脚本中三张表的显式列和字面量行。不运行 SQL，遇到无法判定的格式立即报告。
export function permissionSeeds(sql) {
  const result = { sys_menu: [], sys_api: [], sys_permission: [] };
  const inserts = /^\s*INSERT\s+(?:IGNORE\s+)?INTO\s+\x60?(sys_menu|sys_api|sys_permission)\x60?(?=\s|\()/gim;
  const columns = /\s*\(([^)]+)\)\s*VALUES\s*/iy;
  const token = /\s*('(?:''|\\.|[^'\\])*'|\d+|NULL|[(),;])/iy;
  for (const match of sql.matchAll(inserts)) {
    const table = match[1];
    const fail = () => { throw new Error('无法核对 ' + table + ' 初始化语句，请检查列名与字面量行'); };
    columns.lastIndex = match.index + match[0].length;
    const header = columns.exec(sql);
    if (!header) fail();
    const names = header[1].split(',').map(s => s.trim().replaceAll('\x60', ''));
    if (new Set(names).size !== names.length) fail();
    token.lastIndex = columns.lastIndex;
    function next() {
      const value = token.exec(sql)?.[1];
      if (!value) fail();
      return value;
    }
    let more = true;
    while (more) {
      const row = {};
      if (next() !== '(') fail();
      for (const [i, name] of names.entries()) {
        if (i && next() !== ',') fail();
        const value = next();
        if (/^[(),;]$/.test(value)) fail();
        row[name] = value.startsWith("'") ? value.slice(1, -1).replaceAll("''", "'") : value;
      }
      if (next() !== ')') fail();
      const end = next();
      if (end !== ',' && end !== ';') fail();
      more = end === ',';
      result[table].push(row);
    }
  }
  for (const [table, rows] of Object.entries(result)) {
    if (!rows.length) throw new Error('找不到初始化种子 ' + table);
  }
  return result;
}

// 复用后端保护路由回归中的方法和路径，避免再维护一份公开和本人接口清单。
export function sessionRoutes() {
  const source = readFileSync(backend + 'application/admin/api/internal/handler/permission_registry_test.go', 'utf8');
  const routes = new Set();
  for (const name of ['public', 'own']) {
    const block = new RegExp(name + String.raw`\s*:=\s*map\[string\]bool\s*\{([^}]+)\}`).exec(source);
    const pairs = [...(block?.[1] ?? '').matchAll(/"(\w+) (\/[^"]+)":\s*true/g)];
    if (!pairs.length) throw new Error('无法读取后端权限回归分组 ' + name);
    for (const [, method, path] of pairs) routes.add(routeKey(method, path));
  }
  return routes;
}

// 平台专属操作不全部通过菜单授权。其余操作仍须有对应的菜单或按钮映射。
const platformOnly = new Set([
  'GET /v1/sys/tenant/{}', 'POST /v1/sys/tenant/{}/stop', 'POST /v1/sys/api/sync',
]);
// 资料写入和同步审计导出复用页面授权。不能把任意页面关联当成受限写入的预检。
const pageGrants = new Map([
  ['PUT /v1/sys/profile', '/sys/profile'], ['POST /v1/sys/audit/export', '/sys/audit'],
]);
const guardedReads = new Set(['GET /v1/sys/ai/connections', 'GET /v1/sys/ai/resources']);
// 这些写入由相应界面控件判断操作码，没有共用请求预检。
const controlOnly = new Map([
  ['POST /v1/sys/file/upload', 'sys:file:upload'],
  ['POST /v1/sys/file/upload-multipart', 'sys:file:upload'],
  ['POST /v1/sys/user/{}/security/unlock', 'sys:user:security'],
  ['POST /v1/sys/user/{}/security/revoke-sessions', 'sys:user:security'],
  ['POST /v1/sys/tenant/create', 'sys:tenant:create'],
  ['POST /v1/sys/tenant/{}/start', 'sys:tenant:lifecycle'],
  ['POST /v1/sys/tenant/{}/reset-admin', 'sys:tenant:reset'],
  ['DELETE /v1/sys/tenant/{}', 'sys:tenant:delete'],
]);

export function checkPermissions(client, seeds, precheck = requiredWritePermission, session = sessionRoutes()) {
  const errors = new Set();
  const pending = new Set(client.pending);
  function index(rows, key, label) {
    const map = new Map();
    for (const row of rows) {
      const id = key(row);
      if (!id || map.has(id)) errors.add(label + ' 缺失或重复 ' + id);
      map.set(id, row);
    }
    return map;
  }
  const menus = index(seeds.sys_menu, row => row.id, '菜单 ID');
  const codes = index(seeds.sys_menu.filter(m => m.perm_code), row => row.perm_code, '权限码');
  const apis = index(seeds.sys_api, row => row.id, '接口 ID');
  const routes = index(seeds.sys_api, a => routeKey(a.method, a.path), '接口方法与路径');
  const byApi = new Map();
  const mapped = new Set();
  for (const { menu_id, api_id } of seeds.sys_permission) {
    if (!menus.has(menu_id) || !apis.has(api_id)) {
      errors.add('sys_permission 引用了不存在的菜单或接口 ' + menu_id + '/' + api_id);
      continue;
    }
    if (!byApi.has(api_id)) byApi.set(api_id, new Set());
    const links = byApi.get(api_id);
    if (links.has(menu_id)) errors.add('重复授权 ' + menu_id + '/' + api_id);
    links.add(menu_id);
    mapped.add(menu_id);
  }
  for (const menu of menus.values()) {
    if (menu.type !== '3') continue;
    if (!menu.perm_code || menus.get(menu.parent_id)?.type !== '2') errors.add('操作菜单缺少权限码或父页面 ' + menu.id);
    if (!mapped.has(menu.id)) errors.add('操作菜单未关联接口 ' + menu.perm_code);
  }
  const buttons = new Set();
  for (const { code, where } of client.buttons) {
    const menu = codes.get(code);
    if (menu?.type !== '3' || menu.status !== '1' || menus.get(menu.parent_id)?.status !== '1') {
      errors.add(where + ' 找不到已启用的操作菜单及父页面 ' + code);
    }
    buttons.add(code);
  }
  for (const code of codes.keys()) {
    if (!buttons.has(code) && code !== 'sys:profile:edit') pending.add('未在界面中识别操作码 ' + code);
  }
  let checked = 0;
  let exempt = 0;
  let guards = 0;
  for (const { method, key, sample, where } of client.calls) {
    const label = where + ' ' + key;
    const code = precheck(method, sample);
    const id = routes.get(key)?.id;
    if (!id && key !== 'GET /ping' && key !== 'GET /ready') errors.add(label + ' 未在 sys_api 登记');
    if (session.has(key) || platformOnly.has(key)) {
      if (code) errors.add(label + ' 被额外的前端权限码限制 ' + code);
      exempt++;
      continue;
    }
    const linked = byApi.get(id);
    if (!linked?.size) {
      errors.add(label + ' 缺少 sys_permission 关联');
      continue;
    }
    checked++;
    const expected = code ?? controlOnly.get(key);
    if (code) guards++;
    if (expected) {
      const expectedId = codes.get(expected)?.id;
      if (!linked.has(expectedId)) errors.add(label + ' 与权限码未关联 ' + expected);
      else if (linked.size > 1) {
        // 多个菜单可合法共用接口，但额外授权可能超出前端预检范围。
        for (const mid of linked) {
          const menu = menus.get(mid);
          if (mid !== expectedId) pending.add(label + ' 额外关联菜单 ' + (menu.perm_code || menu.path || mid));
        }
      }
      if (!buttons.has(expected)) errors.add(label + ' 找不到前端操作权限码 ' + expected);
    } else if (pageGrants.has(key)) {
      if (![...linked].some(mid => menus.get(mid).type === '2' && menus.get(mid).path === pageGrants.get(key))) {
        errors.add(label + ' 缺少页面授权 ' + pageGrants.get(key));
      }
    } else if (method !== 'GET' || guardedReads.has(key)) {
      errors.add(label + ' 缺少受限操作的前端权限预检');
    }
  }
  return {
    pending: [...pending], errors: [...errors],
    summary: '权限核对 ' + buttons.size + ' 个界面操作码，' + checked + ' 处请求关联，' + guards +
      ' 处请求预检，' + exempt + ' 处公开、本人或平台专属调用，待核对 ' + pending.size + '，错误 ' + errors.size,
  };
}

if (import.meta.main ?? (process.argv[1] && import.meta.filename === resolve(process.argv[1]))) {
  if (process.argv.length !== 2) throw new Error('权限核对不接受额外参数');
  const seeds = permissionSeeds(readFileSync(backend + 'data/db/init/mysql-all.sql', 'utf8'));
  printReport(withClient(client => checkPermissions(client, seeds), { buttons: true }));
}
