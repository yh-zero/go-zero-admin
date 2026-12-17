import { execFileSync } from 'node:child_process';
import { appendFileSync, copyFileSync, cpSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { basename, dirname, join, resolve } from 'node:path';

const here = import.meta.dirname;
const root = resolve(here, '../..');
const read = path => readFileSync(path, 'utf8').replaceAll('\r\n', '\n');

// 只在新副本中插入已核对的注册项。框架入口变动时停止，避免写出不完整的示例。
function insert(file, anchor, code) {
  const original = read(file);
  if (original.split(anchor).length !== 2) {
    console.error('需要核对示例注册位置', file, anchor);
    throw new Error('入口不唯一');
  }
  writeFileSync(file, original.replace(anchor, () => anchor + '\n' + code));
}

export function prepareSources(destination) {
  const out = resolve(destination);
  if (existsSync(out)) {
    console.error('请指定不存在的新目录，已有目录不会被覆盖。');
    throw new Error('目录已存在');
  }
  const files = execFileSync('git', ['ls-files', '-z', '--', 'go-zero-admin', 'go-zero-admin-react', 'compose*.yaml',
    '.github/scripts', '.gitignore', 'ai_document', 'AGENTS.md', 'README.md', 'LICENSE'], { cwd: root, encoding: 'utf8' });
  // 兼容尚未提交的开发源码，不复制本地数据库、环境配置或依赖目录。
  const added = execFileSync('git', ['ls-files', '-z', '--others', '--exclude-standard', '--',
    'go-zero-admin/application/*.go', 'go-zero-admin/pkg/*.go', 'go-zero-admin/test/*.go', 'go-zero-admin-react/src/*.ts',
    'go-zero-admin-react/src/*.tsx', 'go-zero-admin-react/scripts/*.test.mjs', 'go-zero-admin-react/scripts/*.browser.js',
    'go-zero-admin/data/scripts/*.ps1', 'go-zero-admin/data/db/business/README.md', 'ai_document/module-example.md',
    '.github/scripts/*.mjs', 'go-zero-admin/data/db/business/examples/device/000001_device.up.sql'],
    { cwd: root, encoding: 'utf8' });
  mkdirSync(out);
  // 副本也能运行 dev doctor，但不能继承原仓库的 Git 元数据。
  for (const name of ['go-zero', 'zero-skills']) {
    const from = join(root, '.ai-context', name);
    if (existsSync(from)) cpSync(from, join(out, '.ai-context', name), {
      recursive: true, filter: file => basename(file) !== '.git',
    });
  }
  for (const file of (files + added).split('\0').filter(Boolean)) {
    if (file.startsWith('go-zero-admin/data/db/business/examples/')) continue;
    mkdirSync(dirname(join(out, file)), { recursive: true });
    copyFileSync(join(root, file), join(out, file));
  }
  const backend = join(out, 'go-zero-admin');
  const admin = join(backend, 'application/admin');
  const web = join(out, 'go-zero-admin-react/src');
  const sql = join(backend, 'data/db/business');
  mkdirSync(sql, { recursive: true });
  copyFileSync(join(root, 'go-zero-admin/data/db/business/examples/device/000001_device.up.sql'), join(sql, '000001_device.up.sql'));
  cpSync(join(here, 'backend'), admin, { recursive: true });
  cpSync(join(here, 'web'), web, { recursive: true });
  copyFileSync(join(here, 'check.mjs'), join(out, '.github/scripts/check-device.mjs'));
  copyFileSync(join(here, '000002_device_permissions.up.sql'), join(sql, '000002_device_permissions.up.sql'));
  insert(join(admin, 'api/desc/admin.api'), 'import "sys/dict.api"', 'import "sys/device.api"');
  appendFileSync(join(admin, 'rpc/desc/admin.proto'), '\n' + read(join(here, 'device.proto.inc')));
  const entry = join(admin, 'rpc/admin.go');
  insert(entry, 'import (', '\tdeviceserviceServer "go-zero-admin/application/admin/rpc/internal/server/deviceservice"');
  insert(entry, 'adminpb.RegisterDictServiceServer(grpcServer, dictserviceServer.NewDictServiceServer(ctx))',
    '\t\tadminpb.RegisterDeviceServiceServer(grpcServer, deviceserviceServer.NewDeviceServiceServer(ctx))');
  const api = join(admin, 'api/internal/svc/service_context.go');
  insert(api, 'import (', '\tdeviceserviceclient "go-zero-admin/application/admin/rpc/client/deviceservice"');
  insert(api, 'type ServiceContext struct {', '\tDeviceRpc deviceserviceclient.DeviceService');
  insert(api, 'svcCtx := &ServiceContext{', '\t\tDeviceRpc: deviceserviceclient.NewDeviceService(adminRpc),');
  const rpc = join(admin, 'rpc/internal/svc/service_context.go');
  insert(rpc, 'type ServiceContext struct {', '\tBizDeviceModel model.BizDeviceModel');
  insert(rpc, 'model.NewSysDictModel(conn, c.CacheRedis),', '\t\tBizDeviceModel: model.NewBizDeviceModel(conn, c.CacheRedis),');
  const scope = join(admin, 'rpc/internal/model/user_action_scope.go');
  const spec = join(backend, 'pkg/cmd/dev/spec.go');
  insert(spec, 'case "/v1/sys/export/tasks/{id}/download",', '\t\t\t\t"/v1/sys/device/export",');
  insert(scope, 'var scopedUserOperations = [...]UserScopeAction{', [
    '\t{"read", "GET", "/v1/sys/device/list"}, {"read", "GET", "/v1/sys/device/:id"},',
    '\t{"write", "POST", "/v1/sys/device/create"}, {"write", "PUT", "/v1/sys/device/:id"},',
    '\t{"write", "DELETE", "/v1/sys/device/:id/:version"}, {"export", "POST", "/v1/sys/device/export"},',
  ].join('\n'));
  const registry = join(web, 'router/registry.ts');
  insert(registry, 'export const pages = {', "  device: lazy(() => import('../pages/device')),");
  insert(registry, 'export const pageLinks = [', "  { name: 'device', path: '/sys/device', title: '设备管理', icon: 'database' },");
  insert(join(web, 'utils/queryKeys.ts'), 'export const queryKeys = {', "  deviceList: 'deviceList', deviceDetail: 'deviceDetail',");
  insert(join(web, 'utils/permissions.ts'), 'const verb = method.toUpperCase();', [
    "  if (verb === 'POST' && url === '/sys/device/create') return 'sys:device:create';",
    "  if (verb === 'POST' && url === '/sys/device/export') return 'sys:device:export';",
    "  if (verb === 'PUT' && /^\\/sys\\/device\\/\\d+$/.test(url)) return 'sys:device:update';",
    "  if (verb === 'DELETE' && /^\\/sys\\/device\\/\\d+\\/\\d+$/.test(url)) return 'sys:device:delete';",
  ].join('\n'));
  execFileSync('gofmt', ['-w', entry, api, rpc, scope, spec], { cwd: backend, windowsHide: true });
  return { out, backend, sql };
}

export async function createDeviceExample(destination, { env, history, testDatabase }) {
  const { out, backend, sql } = prepareSources(destination);
  const run = (bin, ...args) => execFileSync(bin, args, { cwd: backend, env, windowsHide: true, stdio: 'inherit' });
  const go = (...args) => run('go', 'run', '-mod=readonly', ...args);
  const generate = (...args) => go('./pkg/cmd/dev', 'gen', ...args);
  go('./pkg/cmd/migrate', '-business', 'up');
  go('./pkg/cmd/migrate', '-business', 'up');
  // 在空库上跑真实迁移，再把两份示例脚本及其成功记录写入副本的新库初始化入口。
  const receipt = await history();
  if (!receipt.includes('000002_device_permissions.up.sql')) throw new Error('业务版本记录不完整');
  appendFileSync(join(backend, 'data/db/init/mysql-all.sql'), [
    '\nSET NAMES utf8mb4;', read(join(sql, '000001_device.up.sql')), read(join(sql, '000002_device_permissions.up.sql')), receipt, '',
  ].join('\n'));
  generate('model', 'admin', 'biz_device');
  generate('rpc', 'admin');
  generate('api');
  generate('swagger');
  run('go', 'build', '-mod=readonly', './application/admin/...');
  for (const pkg of ['api/internal/handler', 'api/internal/handler/device', 'api/internal/logic/device',
    'rpc/internal/logic/deviceservice', 'rpc/internal/model']) {
    await testDatabase('./application/admin/' + pkg, env, backend, ['-run', 'Device|ProtectedRoutes']);
  }
  console.log('设备示例源码与独立库验证完成', out);
}
