import { execFileSync } from 'node:child_process';
import { appendFileSync, copyFileSync, existsSync, lstatSync, mkdirSync, readFileSync, symlinkSync, unlinkSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

const here = import.meta.dirname;
const root = resolve(here, '../..');
const read = path => readFileSync(path, 'utf8').replaceAll('\r\n', '\n');

// 只复制已登记的发布配置。数据库仅带当前初始化入口和迁移链，不带备份、租户实例或本机配置。
export function projectFiles(cwd) {
  const list = (...args) => execFileSync('git', ['ls-files', '-z', ...args], { cwd, encoding: 'utf8' })
    .split('\0').filter(Boolean);
  const under = (dir, ...paths) => paths.map(path => dir + '/' + path);
  const templates = list('--cached', '--recurse-submodules', '--',
    '.ai-context/go-zero', '.ai-context/zero-skills', '.gitignore', 'AGENTS.md', 'README.md', 'LICENSE',
    ...under('ai_document/screenshots', '*.jpg', '*.gif', '*.png'),
    ...under('go-zero-admin', 'AGENTS.md', 'go.mod', 'go.sum', '.env.local.example', 'data/api/generated/admin.json',
      'data/db/init/mysql-all.sql', 'docker-compose.yml', 'docker-compose.observability.yml',
      'application/admin/api/etc/admin.yaml', 'pkg/cmd/migrate/etc/migrate.yaml',
      ...['admin', 'ai', 'app', 'file', 'tenant'].map(name => 'application/' + name + '/rpc/etc/' + name + '.yaml')),
    ...under('go-zero-admin/docker', 'Dockerfile', 'nginx/nginx.conf', 'nginx/conf.d/.gitkeep',
      'etc/admin-api.yaml', 'etc/admin-rpc.yaml', 'etc/ai-rpc.yaml', 'etc/app-rpc.yaml', 'etc/file-rpc.yaml',
      'etc/tenant-rpc.yaml', 'etc/migrate.yaml', 'tenant-stack/docker-compose.tenant.yml', 'tenant-stack/tenant.conf.template'),
    ...under('go-zero-admin/docker/quickstart', 'Dockerfile', 'Dockerfile.dockerignore', 'admin-api.yaml',
      'file-rpc.yaml', 'images.yaml', 'init-buckets.sh', 'nginx.conf'),
    ...under('go-zero-admin/docker/observability', 'alertmanager/alertmanager.yml', 'prometheus.yml',
      'prometheus.rules.yml', 'prometheus.rules.test.yml', 'grafana/dashboards/*.json',
      'grafana/provisioning/dashboards/dashboards.yml', 'grafana/provisioning/datasources/prometheus.yml'),
    ...under('go-zero-admin-react', 'AGENTS.md', 'README.md', '.gitignore', '.node-version', '.oxlintrc.json',
      '.env.example', 'index.html', 'package.json', 'pnpm-lock.yaml', 'tsconfig*.json', 'vite.config.ts',
      'public/*.svg', 'public/*.png', 'public/*.riv', 'scripts/seed-test-data.sql', 'scripts/seed-full-test-data.sql', 'scripts/seed-test-data.ps1'));
  // 新增但尚未暂存的源码也要参与组装，避免只复制组件、遗漏样式或迁移。
  const sources = list('--cached', '--others', '--exclude-standard', '--',
    'dev.ps1', 'dev.sh', 'compose.yaml', 'compose.files.yaml', 'compose.ai.yaml', '.github/scripts/*.mjs', 'ai_document/*.md',
    ...under('go-zero-admin', 'application/*.go', 'application/*.api', 'application/*.proto', 'pkg/*.go',
      'test/*.go', 'test/*.ps1', 'data/scripts/*.ps1', 'data/db/business/README.md',
      'data/db/migrations/README.md', 'data/db/migrations/*.up.sql', 'data/db/migrations/*.down.sql'),
    ...under('go-zero-admin-react', 'src/*.ts', 'src/*.tsx', 'src/*.css', 'src/*.png', 'src/*.svg', 'scripts/*.mjs', 'scripts/*.browser.js'),
    ...under('examples/device', 'backend/*.go', 'backend/*.api', 'web/*.ts', 'web/*.tsx'));
  return [...templates, ...sources].filter(file => {
    if (!file.endsWith('.example') && /(^|\/)(node_modules|dist|\.?tmp[^/]*|\.git)(\/|$)|\.(local|tmp|bak|env)(\.|$)/i.test(file)) return false;
    if (file.endsWith('.sql') && file.includes('/migrations/') && !/\/\d+_[a-z0-9_]+\.(up|down)\.sql$/.test(file)) return false;
    // 未暂存的删除仍在 Git 索引中；也不跟随符号链接读取示例范围外的文件。
    return lstatSync(join(cwd, file), { throwIfNoEntry: false })?.isFile();
  });
}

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
  const files = projectFiles(root);
  mkdirSync(out);
  for (const file of files) {
    const target = join(out, file.replace(/^examples\/device\/backend\//, 'go-zero-admin/application/admin/')
      .replace(/^examples\/device\/web\//, 'go-zero-admin-react/src/'));
    mkdirSync(dirname(target), { recursive: true });
    copyFileSync(join(root, file), target);
  }
  const backend = join(out, 'go-zero-admin');
  const admin = join(backend, 'application/admin');
  const web = join(out, 'go-zero-admin-react/src');
  const sql = join(backend, 'data/db/business');
  mkdirSync(sql, { recursive: true });
  copyFileSync(join(root, 'go-zero-admin/data/db/business/examples/device/000001_device.up.sql'), join(sql, '000001_device.up.sql'));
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
  generate('all', 'rpc:admin', 'api');
  run('go', 'build', '-mod=readonly', './application/admin/...');
  for (const pkg of ['api/internal/handler', 'api/internal/handler/device', 'api/internal/logic/device',
    'rpc/internal/logic/deviceservice', 'rpc/internal/model']) {
    await testDatabase('./application/admin/' + pkg, env, backend, ['-run', 'Device|ProtectedRoutes']);
  }
  console.log('设备示例源码与独立库验证完成', out);
}

// 只复用原仓库的开发依赖，不安装依赖或覆盖副本的 node_modules。
if (process.argv[2] === '--typecheck' && import.meta.filename === resolve(process.argv[1])) {
  const cwd = resolve(process.argv[3], 'go-zero-admin-react');
  const modules = join(root, 'go-zero-admin-react/node_modules');
  const link = join(cwd, 'node_modules');
  symlinkSync(modules, link, 'junction');
  try {
    const run = (...args) => execFileSync(process.execPath, args, { cwd, windowsHide: true, stdio: 'inherit' });
    run(join(modules, 'typescript/bin/tsc'), '--noEmit', '-p', 'tsconfig.app.json');
    run('scripts/check-contract.mjs', resolve(cwd, '../go-zero-admin/data/api/generated/client.json'));
    run('scripts/check-permissions.mjs');
  } finally {
    unlinkSync(link);
  }
}
