import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { mkdir, mkdtemp, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { basename, dirname, join, resolve } from 'node:path';
import { releaseImages, targets } from './quickstart-release.mjs';

const [prefix, version, digests] = process.argv.slice(2);
assert.match(prefix, /^(?:ghcr\.io\/[a-z0-9_.-]+\/[a-z0-9_.-]+|gozero-local)$/);
assert.match(version, /^(?:v\d+\.\d+\.\d+(?:-[A-Za-z0-9.-]+)?|local-[a-z0-9]+)$/);
const published = prefix.startsWith('ghcr.io/');
const slug = published ? prefix.slice('ghcr.io/'.length) : 'yh-zero/go-zero-admin';
const docs = `https://github.com/${slug}/tree/${published ? version : 'main'}`;
const images = published ? releaseImages(prefix, JSON.parse(digests)) :
  targets.map(name => ({ name, local: `${prefix}/${name}:${version}` }));
const output = resolve('dist');
await mkdir(output, { recursive: true });
const staging = await mkdtemp(join(output, '.quickstart-'));

async function write(path, content) {
  const dest = join(staging, path);
  await mkdir(dirname(dest), { recursive: true });
  await writeFile(dest, content.replaceAll('\r\n', '\n'), { flag: 'wx' });
}

async function archive(label) {
  const name = `go-zero-admin-${label}-${version}.tar.gz`;
  const file = join(output, name);
  execFileSync('tar', ['-czf', file, '-C', staging, '.'], { stdio: 'inherit' });
  const hash = createHash('sha256');
  for await (const buf of createReadStream(file)) hash.update(buf);
  await writeFile(file + '.sha256', `${hash.digest('hex')}  ${name}\n`);
  console.log(name);
}

async function configureImages(offline) {
  const services = Object.fromEntries(images.map(({ name, local, remote }) =>
    [name, offline ? { image: local, pull_policy: 'never' } : { image: remote }]));
  const path = join(staging, 'go-zero-admin/docker/quickstart/images.yaml');
  await writeFile(path, JSON.stringify({ services }, null, 2) + '\n');
  const config = JSON.parse(execFileSync('docker', ['compose', '-f', 'compose.yaml', '-f', 'compose.files.yaml',
    '-f', 'compose.ai.yaml', '--profile', 'migrate', 'config', '--format', 'json'], { cwd: staging, encoding: 'utf8' }));
  for (const [name, service] of Object.entries(config.services)) {
    assert(service.image && !service.build, `${name} 仍需构建`);
  }
  for (const [name, target] of Object.entries({
    api: 'core', 'admin-rpc': 'core', 'file-rpc': 'files', 'ai-rpc': 'ai', migrate: 'migrate', web: 'web',
  })) {
    assert.equal(config.services[name].image, services[target].image);
    if (offline) assert.equal(config.services[name].pull_policy, 'never');
  }
}

try {
  // 只包含启动和升级所需的固定清单，排除本机配置、备份及构建上下文。
  const migrations = 'go-zero-admin/data/db/migrations';
  const sql = (await readdir(migrations)).filter(name => /^\d+_[a-z0-9_]+\.(up|down)\.sql$/.test(name));
  assert(sql.some(name => name.endsWith('.up.sql')), '未找到迁移脚本');
  for (const path of [
    'LICENSE', 'compose.yaml', 'compose.files.yaml', 'compose.ai.yaml', 'go-zero-admin/data/db/init/mysql-all.sql',
    'go-zero-admin/docker/etc/admin-rpc.yaml', 'go-zero-admin/docker/etc/ai-rpc.yaml', 'go-zero-admin/docker/etc/migrate.yaml',
    'go-zero-admin/docker/quickstart/admin-api.yaml', 'go-zero-admin/docker/quickstart/file-rpc.yaml',
    'go-zero-admin/docker/quickstart/init-buckets.sh', ...sql.map(name => migrations + '/' + name),
  ]) {
    await write(path, await readFile(path, 'utf8'));
  }
  await write('README.md', `# go-zero-admin ${version} · linux/amd64

本机演示需要 Docker 和 Compose 2.24+。解压至新目录，确认不会意外复用同名 gozero-quickstart 项目的数据卷。

若目录下有 images.tar，先执行 \`docker load -i images.tar\`。首次启动还需要本地已有或可以拉取 MySQL、Redis 及可选的 RustFS 镜像。

空卷自动初始化。已有数据库先停止应用写入，保持目标 MySQL 运行，备份并验证恢复后按[迁移说明](${docs}/go-zero-admin/data/db/migrations)升级。确认没有指向其他库的 MYSQL_DATASOURCE 后，在解压目录执行 \`docker compose --profile migrate run --rm --no-deps migrate status\` 查看版本，将末尾的 status 换成 up 才会升级。已执行过的历史迁移不会重放。

- 基础后台运行 \`docker compose up -d --wait\`
- 启用文件和头像运行 \`docker compose -f compose.yaml -f compose.files.yaml up -d --wait\`
- [配置 Dify 或 RAGFlow](${docs}/ai_document/dev-guide.md#ai-与邮件) 后运行 \`docker compose -f compose.yaml -f compose.ai.yaml up -d --wait\`。需要文件时在 up 前追加 \`-f compose.files.yaml\`。上游平台需独立部署。

访问 http://127.0.0.1:18080 ，演示登录信息见[快速开始](${docs}#快速开始)。演示凭据公开，请勿直接对外开放。使用相同的 Compose 文件组合执行 \`down\` 即可停止并保留数据卷。
`);
  if (published) {
    await configureImages(false);
    await archive('compose');
    // 从发布摘要生成随包镜像，避免 docker save/load 丢失仓库摘要后又向远程拉取。
    for (const { remote, local } of images) {
      execFileSync('docker', ['pull', remote], { stdio: 'inherit' });
      execFileSync('docker', ['tag', remote, local], { stdio: 'inherit' });
    }
  }
  await configureImages(true);
  execFileSync('docker', ['image', 'save', '-o', join(staging, 'images.tar'),
    ...images.map(image => image.local)], { stdio: 'inherit' });
  await archive('linux-amd64');
} finally {
  if (dirname(staging) === output && basename(staging).startsWith('.quickstart-')) {
    await rm(staging, { recursive: true, force: true });
  }
}
