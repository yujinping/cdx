import test from 'node:test';
import assert from 'node:assert/strict';

import { diagSnapshot } from './diag.js';

test('诊断快照只读地报告窗口、条目、DOM 与缓存规模', () => {
  const state = {
    threadId: 't1',
    items: new Map([['a', {}], ['b', {}], ['c', {}]]),
    order: ['a', 'b', 'c'],
    historyTurns: [{ id: 't1' }, { id: 't2' }],
    historyTailTrimmed: true,
    pendingPaint: new Set(['a', 'b']),
  };
  const cache = { size: 4, chars: () => 123 };
  const doc = {
    querySelectorAll: (sel) => (sel === '#messages .item' ? [{}, {}, {}] : []),
    getElementsByTagName: () => new Array(42),
  };
  const snap = diagSnapshot({ state, markdownCache: cache, doc });
  assert.deepEqual(snap, {
    threadId: 't1',
    turns: 2,
    items: 3,
    domItemNodes: 3,
    documentNodes: 42,
    markdownCache: { entries: 4, chars: 123 },
    pendingPaint: 2,
    trimmed: true,
  });
});

test('诊断快照在缺少 DOM / 集合时也不抛错', () => {
  const snap = diagSnapshot({ state: {}, markdownCache: { size: 0, chars: () => 0 } });
  assert.equal(snap.turns, 0);
  assert.equal(snap.items, 0);
  assert.equal(snap.domItemNodes, 0);
  assert.equal(snap.documentNodes, 0);
  assert.equal(snap.trimmed, false);
});
