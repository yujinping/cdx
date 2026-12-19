import test from 'node:test';
import assert from 'node:assert/strict';

import { neighborSession } from './shortcuts.js';

test('neighborSession：上下切换不循环，到边界返回 null', () => {
  const ids = ['a', 'b', 'c'];
  assert.equal(neighborSession(ids, 'b', 1), 'c');
  assert.equal(neighborSession(ids, 'b', -1), 'a');
  assert.equal(neighborSession(ids, 'a', -1), null);
  assert.equal(neighborSession(ids, 'c', 1), null);
});

test('neighborSession：当前会话不在列表里时从头/尾进入', () => {
  assert.equal(neighborSession(['a', 'b'], null, 1), 'a');
  assert.equal(neighborSession(['a', 'b'], null, -1), 'b');
  assert.equal(neighborSession(['a', 'b'], 'x', 1), 'a');
  assert.equal(neighborSession([], 'a', 1), null);
  assert.equal(neighborSession(null, 'a', 1), null);
});
