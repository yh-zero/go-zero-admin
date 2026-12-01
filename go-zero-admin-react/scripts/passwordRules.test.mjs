import test from 'node:test';
import assert from 'node:assert/strict';
import { newPasswordRules } from '../src/utils/passwordRules.ts';

const length = newPasswordRules[1].validator;
const strength = newPasswordRules[2].validator;

test('密码规则要求同时包含字母和数字', async () => {
  await assert.doesNotReject(() => strength({}, 'Admin@123456'));
  await assert.doesNotReject(() => strength({}, '用户密码abc123'));
  await assert.rejects(() => strength({}, 'abcdefgh'), /字母和数字/);
  await assert.rejects(() => strength({}, '12345678'), /字母和数字/);
  await assert.doesNotReject(() => strength({}, ''));
  await assert.doesNotReject(() => strength({}, 'abcdefg１'));
  await assert.rejects(() => strength({}, 'abcdefⅫ'), /字母和数字/);
  await assert.rejects(() => strength({}, 'abcdef²'), /字母和数字/);
  await assert.doesNotReject(() => length({}, '😀😀😀😀abc1'));
  await assert.rejects(() => length({}, '😀😀😀😀ab1'), /8 个字符/);
});

test('密码规则保留长度与字节上限', () => {
  const byteLimit = newPasswordRules[3].validator;
  return Promise.all([
    assert.doesNotReject(() => byteLimit({}, 'Abc12345')),
    assert.doesNotReject(() => byteLimit({}, '😀😀😀😀abc1')),
    assert.rejects(() => byteLimit({}, 'A'.repeat(73)), /72 字节/),
  ]);
});
