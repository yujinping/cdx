import test from 'node:test';
import assert from 'node:assert/strict';

import { pinnedMaxOf, pinWorkspace, unpinWorkspace, moveWorkspace } from './wspins.js';

const ws = (path, pinned = false, pinnedAt = 0) => ({
  path,
  addedAt: 1,
  ...(pinned ? { pinned: true, pinnedAt } : {}),
});
const paths = (list) => list.map((w) => w.path);
const pinnedPaths = (list) => list.filter((w) => w.pinned).map((w) => w.path);

test('pinnedMaxOf 默认 3，钳制到 1–9 的整数', () => {
  assert.equal(pinnedMaxOf(undefined), 3);
  assert.equal(pinnedMaxOf({}), 3);
  assert.equal(pinnedMaxOf({ pinnedMax: 5 }), 5);
  assert.equal(pinnedMaxOf({ pinnedMax: 0 }), 1);
  assert.equal(pinnedMaxOf({ pinnedMax: -2 }), 1);
  assert.equal(pinnedMaxOf({ pinnedMax: 99 }), 9);
  assert.equal(pinnedMaxOf({ pinnedMax: 3.7 }), 3);
  assert.equal(pinnedMaxOf({ pinnedMax: 'x' }), 3);
});

test('pin 把工作区放到第一行并写入 pinnedAt', () => {
  const list = [ws('/a'), ws('/b'), ws('/c')];
  const res = pinWorkspace(list, '/c', 3, 1000);
  assert.equal(res.ok, true);
  assert.deepEqual(paths(res.list), ['/c', '/a', '/b']);
  assert.deepEqual(pinnedPaths(res.list), ['/c']);
  assert.equal(res.list[0].pinnedAt, 1000);
  // 不改动原数组
  assert.deepEqual(paths(list), ['/a', '/b', '/c']);
});

test('重复 pin 幂等：不重复行、不改 pinnedAt、顺序不变', () => {
  const list = [ws('/b', true, 2000), ws('/a', true, 1000), ws('/c')];
  const res = pinWorkspace(list, '/b', 3, 9999);
  assert.equal(res.ok, true);
  assert.equal(res.evicted, 0);
  assert.deepEqual(paths(res.list), ['/b', '/a', '/c']);
  assert.equal(res.list[0].pinnedAt, 2000);
  assert.equal(pinnedPaths(res.list).length, 2);
});

test('满员时 pin 挤掉最早置顶，置顶永远成功', () => {
  const list = [ws('/b', true, 3000), ws('/a', true, 2000), ws('/c', true, 1000), ws('/d')];
  const res = pinWorkspace(list, '/d', 3, 4000);
  assert.equal(res.ok, true);
  assert.equal(res.evicted, 1);
  assert.deepEqual(paths(res.list), ['/d', '/b', '/a', '/c']);
  assert.deepEqual(pinnedPaths(res.list), ['/d', '/b', '/a']);
  assert.equal(res.list[3].pinned, undefined);
  assert.equal(res.list[3].pinnedAt, undefined);
  // 原数组不变
  assert.deepEqual(paths(list), ['/b', '/a', '/c', '/d']);
});

test('上限为 1 时新置顶挤掉唯一旧置顶', () => {
  const list = [ws('/a', true, 1000), ws('/b')];
  const res = pinWorkspace(list, '/b', 1, 2000);
  assert.equal(res.ok, true);
  assert.deepEqual(paths(res.list), ['/b', '/a']);
  assert.deepEqual(pinnedPaths(res.list), ['/b']);
});

test('unpin 回到置顶块之后的第一个位置', () => {
  const list = [ws('/a', true, 3000), ws('/b', true, 2000), ws('/c', true, 1000), ws('/d')];
  const res = unpinWorkspace(list, '/b');
  assert.equal(res.ok, true);
  assert.deepEqual(paths(res.list), ['/a', '/c', '/b', '/d']);
  assert.deepEqual(pinnedPaths(res.list), ['/a', '/c']);
  assert.equal(res.list[2].pinned, undefined);
  assert.equal(res.list[2].pinnedAt, undefined);
});

test('unpin 不存在或未置顶时幂等', () => {
  const list = [ws('/a', true, 1000), ws('/b')];
  assert.deepEqual(paths(unpinWorkspace(list, '/b').list), ['/a', '/b']);
  assert.deepEqual(paths(unpinWorkspace(list, '/missing').list), ['/a', '/b']);
});

test('moveWorkspace 在同一块内前后移动', () => {
  const list = [ws('/p1', true, 2000), ws('/p2', true, 1000), ws('/a'), ws('/b'), ws('/c')];
  let res = moveWorkspace(list, 2, 4, true);
  assert.equal(res.ok, true);
  assert.deepEqual(paths(res.list), ['/p1', '/p2', '/b', '/c', '/a']);
  res = moveWorkspace(res.list, 0, 1, false);
  assert.equal(res.ok, true);
  assert.deepEqual(paths(res.list), ['/p1', '/p2', '/b', '/c', '/a']);
  res = moveWorkspace(list, 0, 1, true);
  assert.equal(res.ok, true);
  assert.deepEqual(paths(res.list), ['/p2', '/p1', '/a', '/b', '/c']);
});

test('moveWorkspace 跨块或越界拒绝，且不改动入参', () => {
  const list = [ws('/p', true, 1000), ws('/a'), ws('/b')];
  assert.equal(moveWorkspace(list, 0, 1, false).ok, false);
  assert.equal(moveWorkspace(list, 1, 0, false).ok, false);
  assert.equal(moveWorkspace(list, 1, 9, true).ok, false);
  assert.equal(moveWorkspace(list, -1, 1, true).ok, false);
  assert.deepEqual(paths(list), ['/p', '/a', '/b']);
});
