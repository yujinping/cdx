import test from 'node:test';
import assert from 'node:assert/strict';

import { workspaceChoices } from './workspaces.js';

const paths = (rows) => rows.map((r) => r.value);

test('按传入顺序列出，label 是目录名，desc 是完整路径', () => {
  const out = workspaceChoices(
    [
      { path: '/Users/edy/ws/cdx', exists: true },
      { path: '/Users/edy/ws/blog', exists: true },
    ],
    '/Users/edy/ws/cdx',
    [],
  );
  assert.deepEqual(paths(out), ['/Users/edy/ws/cdx', '/Users/edy/ws/blog']);
  assert.equal(out[0].label, 'cdx');
  assert.equal(out[0].desc, '/Users/edy/ws/cdx');
});

test('隐藏与不存在的跳过，但当前目录例外', () => {
  const out = workspaceChoices(
    [
      { path: '/a/keep', exists: true },
      { path: '/a/hidden', exists: true },
      { path: '/a/gone', exists: false },
      { path: '/a/current-hidden', exists: true },
    ],
    '/a/current-hidden',
    ['/a/hidden', '/a/current-hidden'],
  );
  assert.deepEqual(paths(out), ['/a/keep', '/a/current-hidden']);
});

test('当前目录不在已保存列表里时追加到末尾', () => {
  const out = workspaceChoices([{ path: '/a/one', exists: true }], '/b/two', []);
  assert.deepEqual(paths(out), ['/a/one', '/b/two']);
  assert.equal(out[1].label, 'two');
});

test('重复路径只出现一次', () => {
  const out = workspaceChoices(
    [
      { path: '/a/one', exists: true },
      { path: '/a/one', exists: true },
    ],
    '/a/one',
    [],
  );
  assert.deepEqual(paths(out), ['/a/one']);
});

test('空列表 + 空当前目录返回空', () => {
  assert.deepEqual(workspaceChoices([], '', []), []);
  assert.deepEqual(workspaceChoices(null, null, null), []);
});

test('末尾斜杠与根目录：label 取末段，根目录退回 /', () => {
  const out = workspaceChoices([{ path: '/a/one/', exists: true }, { path: '/', exists: true }], '/a/one/', []);
  assert.deepEqual(paths(out), ['/a/one/', '/']);
  assert.equal(out[0].label, 'one');
  assert.equal(out[1].label, '/');
});
