import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';

export const targets = ['core', 'web', 'migrate', 'files', 'ai'];

// 不用可变版本标签。失败重跑有新的候选名，已发布的包仍引用原来的清单。
export function releaseImages(prefix, digests) {
  return targets.map(name => {
    const digest = digests[name];
    assert.match(digest, /^sha256:[a-f0-9]{64}$/, `${name} 缺少有效的镜像摘要`);
    const repository = `${prefix}/${name}`;
    return { name, remote: `${repository}@${digest}`, local: `${repository}:bundle-${digest.slice(7)}` };
  });
}

// 写权限可见草稿。查询失败直接退出，不能把网络故障或权限错误当成未发布。
export function checkRelease(env, run = execFileSync) {
  const { GITHUB_REPOSITORY: repo, GITHUB_REF_NAME: version, GITHUB_RUN_ID: id, GITHUB_RUN_ATTEMPT: attempt } = env;
  assert.match(version, /^v\d+\.\d+\.\d+(?:-[A-Za-z0-9.-]+)?$/);
  assert.match(id, /^\d+$/);
  assert.match(attempt, /^\d+$/);
  const suffix = `-ci-${id}-${attempt}`;
  const candidate = version.slice(0, 128 - suffix.length) + suffix;
  const api = (...args) => run('gh', ['api', ...args], { encoding: 'utf8' }).trim();
  const tags = api(`repos/${repo}/releases`, '--paginate', '--jq', '.[].tag_name');
  assert(!tags.split(/\r?\n/).includes(version), '此标签已有 Release 或草稿，拒绝重复发布');
  const head = run('git', ['rev-parse', 'HEAD'], { encoding: 'utf8' }).trim();
  const commit = api(`repos/${repo}/commits/refs/tags/${version}`, '--jq', '.sha');
  assert.equal(commit, head, '发布标签已变更');
  return candidate;
}

if (import.meta.main) console.log(checkRelease(process.env));
