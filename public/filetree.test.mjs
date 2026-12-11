import test from 'node:test';
import assert from 'node:assert/strict';

import { treeRows, treeKey } from './filetree.js';

const dir = (name, path) => ({ name, path, type: 'dir' });
const file = (name, path) => ({ name, path, type: 'file' });

const cache = new Map([
  ['/r', [dir('src', '/r/src'), file('a.md', '/r/a.md')]],
  ['/r/src', [file('x.js', '/r/src/x.js'), dir('inner', '/r/src/inner')]],
  ['/r/src/inner', [file('y.js', '/r/src/inner/y.js')]],
]);

const rowsOf = (rows) => rows.map((r) => [r.entry.path, r.depth]);

test('treeRows：只展开根目录时只出现第一层', () => {
  assert.deepEqual(rowsOf(treeRows(cache, '/r', new Set(['/r']))), [
    ['/r/src', 0],
    ['/r/a.md', 0],
  ]);
});

test('treeRows：展开两层按顺序插在父目录后面', () => {
  assert.deepEqual(rowsOf(treeRows(cache, '/r', new Set(['/r', '/r/src']))), [
    ['/r/src', 0],
    ['/r/src/x.js', 1],
    ['/r/src/inner', 1],
    ['/r/a.md', 0],
  ]);
});

test('treeRows：全展开时深度逐层加一', () => {
  const rows = rowsOf(treeRows(cache, '/r', new Set(['/r', '/r/src', '/r/src/inner'])));
  assert.deepEqual(rows, [
    ['/r/src', 0],
    ['/r/src/x.js', 1],
    ['/r/src/inner', 1],
    ['/r/src/inner/y.js', 2],
    ['/r/a.md', 0],
  ]);
});

test('treeRows：从子树起画时用传入的起始深度', () => {
  const rows = rowsOf(treeRows(cache, '/r/src', new Set(['/r/src', '/r/src/inner']), 2));
  assert.deepEqual(rows, [
    ['/r/src/x.js', 2],
    ['/r/src/inner', 2],
    ['/r/src/inner/y.js', 3],
  ]);
});

test('treeRows：缓存缺失 / 空缓存返回空', () => {
  assert.deepEqual(treeRows(cache, '/nope'), []);
  assert.deepEqual(treeRows(new Map(), '/r', new Set(['/r'])), []);
});

test('treeKey：同样的行签名相同，路径/类型/深度/顺序变化都不同', () => {
  const base = treeRows(cache, '/r', new Set(['/r', '/r/src']));
  assert.equal(treeKey(base), treeKey(treeRows(cache, '/r', new Set(['/r', '/r/src']))));

  const noNested = treeRows(cache, '/r', new Set(['/r']));
  assert.notEqual(treeKey(base), treeKey(noNested));

  const retyped = base.map((r, i) => (i === 1 ? { ...r, entry: { ...r.entry, type: 'dir' } } : r));
  assert.notEqual(treeKey(base), treeKey(retyped));

  const deeper = base.map((r, i) => (i === 1 ? { ...r, depth: r.depth + 1 } : r));
  assert.notEqual(treeKey(base), treeKey(deeper));

  const swapped = [base[1], base[0], ...base.slice(2)];
  assert.notEqual(treeKey(base), treeKey(swapped));
});

test('treeKey：空行列表是空串', () => {
  assert.equal(treeKey([]), '');
});
