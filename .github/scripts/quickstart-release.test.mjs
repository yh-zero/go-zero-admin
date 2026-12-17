import assert from 'node:assert/strict';
import test from 'node:test';
import { checkRelease, releaseImages } from './quickstart-release.mjs';

const env = {
  GITHUB_REPOSITORY: 'demo/project', GITHUB_REF_NAME: 'v1.2.3-rc.1',
  GITHUB_RUN_ID: '123', GITHUB_RUN_ATTEMPT: '1',
};

function runner(tags = '', commit = 'revision') {
  return (command, args) => {
    if (command === 'git') return 'revision\n';
    assert.equal(command, 'gh');
    if (args[1].endsWith('/releases')) {
      assert(args.includes('--paginate'));
      return tags;
    }
    assert(args[1].startsWith('repos/demo/project/commits/refs/tags/v'));
    return commit;
  };
}

test('已有发布或草稿、查询错误、标签移动都阻止写入', () => {
  assert.throws(() => checkRelease(env, runner('v1.2.2\nv1.2.3-rc.1\nv1.2.3')), /已有 Release/);
  assert.throws(() => checkRelease(env, () => { throw new Error('API 故障'); }), /API 故障/);
  assert.throws(() => checkRelease(env, runner('', 'other')), /标签已变更/);
  assert.throws(() => checkRelease({ ...env, GITHUB_REF_NAME: 'v1/invalid' }, runner()));
});

test('部分失败后重跑或同名标签重推都产生独立候选，长版本不截断唯一后缀', () => {
  const first = checkRelease(env, runner());
  assert.equal(first, 'v1.2.3-rc.1-ci-123-1');
  assert.notEqual(checkRelease({ ...env, GITHUB_RUN_ATTEMPT: '2' }, runner()), first);
  assert.notEqual(checkRelease({ ...env, GITHUB_RUN_ID: '124' }, runner()), first);
  const long = checkRelease({ ...env, GITHUB_REF_NAME: 'v1.2.3-' + 'a'.repeat(180) }, runner());
  assert.equal(long.length, 128);
  assert(long.endsWith('-ci-123-1'));
});

test('基础、前端、迁移、文件和 AI 镜像分别锁定摘要，完整包的本地标签按仓库和内容隔离', () => {
  const digests = { core: 'sha256:' + 'a'.repeat(64), web: 'sha256:' + 'b'.repeat(64),
    migrate: 'sha256:' + 'c'.repeat(64), files: 'sha256:' + 'd'.repeat(64), ai: 'sha256:' + 'e'.repeat(64) };
  const prefix = 'ghcr.io/demo/project';
  const images = releaseImages(prefix, digests);
  assert.deepEqual(images.map(image => image.name), Object.keys(digests));
  for (const { name, remote, local } of images) {
    assert.equal(remote, `${prefix}/${name}@${digests[name]}`);
    assert.equal(local, `${prefix}/${name}:bundle-${digests[name].slice(7)}`);
    assert.throws(() => releaseImages(prefix, { ...digests, [name]: undefined }));
    assert.throws(() => releaseImages(prefix, { ...digests, [name]: 'latest' }));
  }
});
