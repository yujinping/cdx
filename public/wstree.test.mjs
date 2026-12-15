import test from 'node:test';
import assert from 'node:assert/strict';

import { isAncestor, buildWorkspaceTree, nodeTotal, parentPath } from './wstree.js';

const g = (path, extra = {}) => ({ path, pinned: false, exists: true, threads: [], ...extra });
const threads = (n) => Array.from({ length: n }, (_, i) => ({ id: `${n}-${i}` }));
const paths = (nodes) => nodes.map((n) => n.path);

test('isAncestor 只在严格目录祖先生效，按分隔符边界判断', () => {
  assert.equal(isAncestor('/a', '/a/b'), true);
  assert.equal(isAncestor('/a/', '/a/b'), true);
  assert.equal(isAncestor('/', '/a'), true);
  assert.equal(isAncestor('C:\\a', 'C:\\a\\b'), true);
  assert.equal(isAncestor('/a/b', '/a/bc'), false);
  assert.equal(isAncestor('/a/b', '/a'), false);
  assert.equal(isAncestor('/a', '/a'), false);
  assert.equal(isAncestor('/a', '/a/'), false);
  assert.equal(isAncestor('', '/a'), false);
  assert.equal(isAncestor('/a', ''), false);
});

test('按路径自动嵌套：直接子目录挂到父节点，不合成中间节点', () => {
  const roots = buildWorkspaceTree([g('/a/b/c'), g('/a'), g('/a/b'), g('/a/bc')]);
  assert.deepEqual(paths(roots), ['/a']);
  assert.deepEqual(paths(roots[0].children), ['/a/b', '/a/bc']);
  assert.deepEqual(paths(roots[0].children[0].children), ['/a/b/c']);
  assert.equal(roots[0].children[1].children.length, 0);
});

test('多个候选祖先时选最长（最近）的父节点', () => {
  const roots = buildWorkspaceTree([g('/a'), g('/a/b'), g('/a/b/c')]);
  assert.equal(roots.length, 1);
  const c = roots[0].children[0].children[0];
  assert.equal(c.path, '/a/b/c');
  assert.equal(parentPath(roots, '/a/b/c'), '/a/b');
});

test('兄弟顺序保持输入顺序（置顶块在前由输入决定）', () => {
  const roots = buildWorkspaceTree([
    g('/a', { threads: threads(1) }),
    g('/a/s1', { pinned: true }),
    g('/z'),
    g('/a/s2'),
  ]);
  assert.deepEqual(paths(roots), ['/a', '/z']);
  assert.deepEqual(paths(roots[0].children), ['/a/s1', '/a/s2']);
});

test('total 汇总自身与后代会话数', () => {
  const roots = buildWorkspaceTree([g('/a', { threads: threads(1) }), g('/a/b', { threads: threads(2) }), g('/a/b/c', { threads: threads(1) })]);
  assert.equal(roots[0].total, 4);
  assert.equal(roots[0].children[0].total, 3);
  assert.equal(roots[0].children[0].children[0].total, 1);
  assert.equal(nodeTotal(roots[0]), 4);
});

test('parentPath：根返回 null，子节点返回父路径，未知路径 undefined', () => {
  const roots = buildWorkspaceTree([g('/a'), g('/a/b')]);
  assert.equal(parentPath(roots, '/a'), null);
  assert.equal(parentPath(roots, '/a/b'), '/a');
  assert.equal(parentPath(roots, '/nope'), undefined);
});

test('空输入返回空数组', () => {
  assert.deepEqual(buildWorkspaceTree([]), []);
  assert.deepEqual(buildWorkspaceTree(null), []);
});
