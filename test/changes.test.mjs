import test from 'node:test';
import assert from 'node:assert/strict';
import { changeKind, collectChanges } from '../public/changes.js';

const item = (id, changes, status = 'completed') => [id, { id, type: 'fileChange', status, changes }];

test('changeKind maps add/delete/update to compact badges', () => {
  assert.deepEqual(changeKind('add'), { cls: 'k-added', letter: 'A', text: '新增' });
  assert.deepEqual(changeKind({ type: 'delete' }), { cls: 'k-deleted', letter: 'D', text: '删除' });
  assert.equal(changeKind('update').letter, 'M');
  assert.equal(changeKind(undefined).cls, 'k-modified');
});

test('collectChanges dedupes by path, keeps the last state and sorts', () => {
  const items = new Map([
    item('a', [
      { path: '/w/b.txt', kind: 'add' },
      { path: '/w/a.txt', kind: 'update' },
    ]),
    item('b', [{ path: '/w/b.txt', kind: 'delete' }], 'inProgress'),
    ['plain', { id: 'plain', type: 'agentMessage', text: 'hi' }],
  ]);
  const out = collectChanges(['a', 'b', 'plain'], items);
  assert.deepEqual(out.map((c) => [c.path, c.kind, c.status]), [
    ['/w/a.txt', 'update', 'completed'],
    ['/w/b.txt', 'delete', 'inProgress'],
  ]);
});

test('collectChanges tolerates empty and malformed entries', () => {
  assert.deepEqual(collectChanges([], new Map()), []);
  const items = new Map([item('x', [null, {}, { path: '' }])]);
  assert.deepEqual(collectChanges(['x'], items), []);
});
