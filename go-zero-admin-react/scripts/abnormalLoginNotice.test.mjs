import test from 'node:test';
import assert from 'node:assert/strict';
import { abnormalDismissKey, dismissAbnormal, isAbnormalDismissed } from '../src/components/abnormalLoginNoticeUtils.ts';

function memoryStorage() {
  const data = new Map();
  return { getItem: key => data.get(key) ?? null, setItem: (key, value) => data.set(key, value) };
}

test('异常提醒可关闭，新异常使用新的提醒标识', () => {
  const storage = memoryStorage();
  const first = abnormalDismissKey('session-a', 10);
  const second = abnormalDismissKey('session-a', 11);
  assert.equal(isAbnormalDismissed(storage, first), false);
  dismissAbnormal(storage, first);
  assert.equal(isAbnormalDismissed(storage, first), true);
  assert.equal(isAbnormalDismissed(storage, second), false);
});

test('存储受限时不阻断页面提醒', () => {
  const storage = { getItem() { throw new Error('denied'); }, setItem() { throw new Error('denied'); } };
  assert.equal(isAbnormalDismissed(storage, 'key'), false);
  assert.doesNotThrow(() => dismissAbnormal(storage, 'key'));
});
