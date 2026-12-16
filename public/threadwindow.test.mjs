import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import {
  normalizeWorkspaceSessionLimit,
  workspaceSessionCount,
  workspaceSessionWindow,
  workspaceThreadView,
} from './threadwindow.js';

test('会话上限默认关闭，首次启用采用 10 条，只接受 5/10/15/20', () => {
  assert.deepEqual(normalizeWorkspaceSessionLimit(), { enabled: false, count: 10 });
  assert.deepEqual(normalizeWorkspaceSessionLimit({ enabled: true }), { enabled: true, count: 10 });
  assert.deepEqual(normalizeWorkspaceSessionLimit({ enabled: true, count: 99 }), { enabled: true, count: 10 });
  for (const count of [5, 10, 15, 20]) {
    assert.deepEqual(normalizeWorkspaceSessionLimit({ enabled: true, count }), { enabled: true, count });
  }
});

test('工作区计数只在实际截断时显示可见数/候选数，合成目录汇总子树', () => {
  const real = workspaceSessionCount({ total: 2, candidateTotal: 5 });
  assert.deepEqual({
    label: real.label,
    shown: real.shown,
    candidate: real.candidate,
    truncated: real.truncated,
  }, { label: '2/5', shown: 2, candidate: 5, truncated: true });
  assert.match(real.title, /当前显示 2 条，共 5 条/);

  const synthetic = workspaceSessionCount({
    total: 5,
    children: [
      { total: 2, candidateTotal: 5 },
      { total: 3, candidateTotal: 7 },
    ],
  });
  assert.equal(synthetic.label, '5/12');
  assert.equal(synthetic.truncated, true);
  assert.equal(workspaceSessionCount({ total: 3, candidateTotal: 3 }).label, '3');
  assert.equal(workspaceSessionCount({ total: 3, candidateTotal: 3 }).title, '');
});

test('关闭上限时原样返回完整会话且不修改输入', () => {
  const threads = [{ id: 'a', updatedAt: 2 }, { id: 'b', updatedAt: 1 }];
  const before = threads.map((thread) => ({ ...thread }));
  const result = workspaceSessionWindow(threads, { enabled: false, count: 5 }, 'b');
  assert.deepEqual(result.threads.map((thread) => thread.id), ['a', 'b']);
  assert.equal(result.omitted, 0);
  assert.notEqual(result.threads, threads);
  assert.deepEqual(threads, before);
});

test('启用上限时按最近活动选出 5 条，并保持输入顺序供后续排序', () => {
  const threads = [
    { id: 'old-1', updatedAt: 1 },
    { id: 'new-3', updatedAt: 7 },
    { id: 'new-1', updatedAt: 9 },
    { id: 'old-2', updatedAt: 0 },
    { id: 'new-2', updatedAt: 8 },
    { id: 'new-4', updatedAt: 6 },
    { id: 'new-5', updatedAt: 5 },
  ];
  const result = workspaceSessionWindow(threads, { enabled: true, count: 5 });
  assert.deepEqual(result.threads.map((thread) => thread.id), ['new-3', 'new-1', 'new-2', 'new-4', 'new-5']);
  assert.equal(result.omitted, 2);
});

test('活动时间相同或缺失时按输入先后稳定取窗', () => {
  const threads = [
    { id: 'a', updatedAt: 10 },
    { id: 'b', updatedAt: 10 },
    { id: 'c', updatedAt: 10 },
    { id: 'd', updatedAt: 10 },
    { id: 'e', updatedAt: 10 },
    { id: 'f' },
  ];
  const result = workspaceSessionWindow(threads, { enabled: true, count: 5 });
  assert.deepEqual(result.threads.map((thread) => thread.id), ['a', 'b', 'c', 'd', 'e']);
  assert.equal(result.omitted, 1);
});

test('当前会话在窗口外时占一个位置，仍严格不超过上限', () => {
  const threads = [1, 2, 3, 4, 5, 6, 7].map((time) => ({ id: String(time), updatedAt: time }));
  const result = workspaceSessionWindow(threads, { enabled: true, count: 5 }, '1');
  assert.deepEqual(result.threads.map((thread) => thread.id), ['1', '4', '5', '6', '7']);
  assert.equal(result.threads.length, 5);
  assert.equal(result.omitted, 2);
});

test('名称排序只重排已经入选的会话，数量仍报告完整候选集', () => {
  const threads = [
    { id: 'old-a', name: 'A', updatedAt: 1 },
    { id: 'new-z', name: 'Z', updatedAt: 6 },
    { id: 'new-a', name: 'B', updatedAt: 5 },
    { id: 'new-b', name: 'C', updatedAt: 4 },
    { id: 'new-c', name: 'D', updatedAt: 3 },
    { id: 'new-d', name: 'E', updatedAt: 2 },
  ];
  const result = workspaceThreadView(threads, {
    limit: { enabled: true, count: 5 },
    sort: 'name',
    labelOf: (thread) => thread.name,
  });
  assert.deepEqual(result.threads.map((thread) => thread.id), ['new-a', 'new-b', 'new-c', 'new-d', 'new-z']);
  assert.equal(result.total, 6);
  assert.equal(result.omitted, 1);
});

test('工作区视图接入共享上限，关注视图继续使用筛选后的完整会话', () => {
  const js = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /normalizeWorkspaceSessionLimit,[\s\S]*?workspaceThreadView[\s\S]*?from '\.\/threadwindow\.js'/);
  assert.match(js, /sessionLimit: normalizeWorkspaceSessionLimit\(LS\.get\('ws-session-limit', null\)\)/);
  assert.match(js, /workspaceThreadView\(candidates,\s*\{\s*limit: state\.sessionLimit,\s*sort: state\.sort,\s*currentId: state\.threadId,\s*labelOf: threadLabel/);
  assert.match(js, /allThreads:/);
  assert.match(js, /threadGroups\(\)\.flatMap\(\(g\) => g\.allThreads\)/);
  assert.match(js, /sessionLimitPanel: limitPanel/);
  assert.match(js, /act === 'session-limit-open'/);
  assert.match(js, /act === 'session-limit-count'/);
  assert.match(js, /act === 'session-limit-disable'/);
  assert.doesNotMatch(js, /session-limit-toggle/);
});

test('打开数量面板重绘菜单时，不把内部点击冒泡成菜单外点击', () => {
  const js = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /menu\.addEventListener\('click', \(e\) => \{\s*e\.stopPropagation\(\);\s*const item = e\.target\.closest\('\.ws-menu-item'\);/);
});
