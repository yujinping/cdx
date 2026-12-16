import test from 'node:test';
import assert from 'node:assert/strict';

import {
  DEFAULT_READ_LIMIT,
  READ_LIMIT_OPTIONS,
  attentionGroups,
  attentionReadLimitOf,
  enqueueRead,
  removeRead,
  trimReadQueue,
  workspaceNameOf,
} from './attentionview.js';

const thread = (id, cwd = '/work/alpha') => ({ id, name: `会话 ${id}`, cwd, updatedAt: 1 });

test('attentionReadLimitOf：缺省 3，钳制到 0–9', () => {
  assert.equal(DEFAULT_READ_LIMIT, 3);
  assert.deepEqual(READ_LIMIT_OPTIONS, [0, 1, 2, 3, 4, 5, 6, 7, 8, 9]);
  assert.equal(attentionReadLimitOf(undefined), 3);
  assert.equal(attentionReadLimitOf({}), 3);
  assert.equal(attentionReadLimitOf({ attentionReadLimit: 0 }), 0);
  assert.equal(attentionReadLimitOf({ attentionReadLimit: 7 }), 7);
  assert.equal(attentionReadLimitOf({ attentionReadLimit: 99 }), 9);
  assert.equal(attentionReadLimitOf({ attentionReadLimit: -2 }), 0);
  assert.equal(attentionReadLimitOf({ attentionReadLimit: '4' }), 4);
  assert.equal(attentionReadLimitOf({ attentionReadLimit: 3.8 }), 3);
  assert.equal(attentionReadLimitOf({ attentionReadLimit: 'x' }), 3);
});

test('已读队列：重复入队移到队尾，超上限淘汰队首，0 清空', () => {
  assert.deepEqual(enqueueRead(['a', 'b'], 'c', 3), ['a', 'b', 'c']);
  assert.deepEqual(enqueueRead(['a', 'b', 'c'], 'b', 3), ['a', 'c', 'b']);
  assert.deepEqual(enqueueRead(['a', 'b'], 'c', 2), ['b', 'c']);
  assert.deepEqual(enqueueRead(['a', 'b'], 'c', 0), []);
  assert.deepEqual(removeRead(['a', 'b', 'c'], 'b'), ['a', 'c']);
  assert.deepEqual(removeRead(['a'], 'x'), ['a']);
  assert.deepEqual(trimReadQueue(['a', 'b', 'c'], 2), ['b', 'c']);
  assert.deepEqual(trimReadQueue(['a', 'b'], 0), []);
  assert.deepEqual(trimReadQueue(['a', 'b'], 9), ['a', 'b']);
});

test('工作区名取 cwd 目录名，兼容末尾斜杠与反斜杠', () => {
  assert.equal(workspaceNameOf('/Users/edy/work/cdx'), 'cdx');
  assert.equal(workspaceNameOf('/Users/edy/work/cdx/'), 'cdx');
  assert.equal(workspaceNameOf('C:\\work\\cdx'), 'cdx');
  assert.equal(workspaceNameOf('/'), '/');
  assert.equal(workspaceNameOf(''), '');
});

test('关注分组：优先级互斥，当前未看会话不进未看组', () => {
  const threads = [
    thread('a'),
    thread('b', '/work/beta'),
    thread('c'),
    thread('d'),
    thread('e', '/work/gamma'),
    thread('idle'),
  ];
  const meta = {
    a: { awaiting: true, running: true, unread: false },
    b: { awaiting: false, running: true, unread: true },
    c: { awaiting: false, running: false, unread: true },
    d: { awaiting: false, running: false, unread: true },
    e: { awaiting: false, running: false, unread: false },
  };
  const groups = attentionGroups({
    threads,
    meta,
    currentId: 'd',
    readQueue: ['e'],
    limit: 3,
  });
  assert.deepEqual(groups.map((g) => g.key), ['awaiting', 'running', 'unread', 'read']);
  assert.deepEqual(groups.map((g) => g.label), ['等你处理', '运行中', '刚完成未看', '已读']);
  assert.deepEqual(groups[0].items.map((it) => it.thread.id), ['a']);
  assert.deepEqual(groups[1].items.map((it) => it.thread.id), ['b']);
  assert.deepEqual(groups[2].items.map((it) => it.thread.id), ['c']);
  assert.deepEqual(groups[3].items.map((it) => it.thread.id), ['e']);
  assert.equal(groups[1].items[0].workspace, 'beta');
  assert.equal(groups[3].items[0].workspace, 'gamma');
  assert.ok(!groups.some((g) => g.items.some((it) => it.thread.id === 'idle')));
});

test('关注分组：组内沿用输入顺序，已读按队列顺序且不重复进高优先级组', () => {
  const threads = [thread('t1'), thread('t2'), thread('t3'), thread('t4')];
  const meta = {
    t1: { awaiting: false, running: false, unread: true },
    t2: { awaiting: false, running: false, unread: true },
    t3: { awaiting: true, running: false, unread: false },
  };
  const groups = attentionGroups({
    threads,
    meta,
    currentId: null,
    readQueue: ['t4', 't3', 't2'],
    limit: 3,
  });
  assert.deepEqual(groups.find((g) => g.key === 'awaiting').items.map((it) => it.thread.id), ['t3']);
  assert.deepEqual(groups.find((g) => g.key === 'unread').items.map((it) => it.thread.id), ['t1', 't2']);
  assert.deepEqual(groups.find((g) => g.key === 'read').items.map((it) => it.thread.id), ['t4']);
});

test('关注分组：空组不显示，上限 0 不显示已读组，当前会话运行中仍显示', () => {
  assert.deepEqual(attentionGroups({ threads: [], meta: {}, currentId: null, readQueue: [], limit: 3 }), []);

  const threads = [thread('run'), thread('done')];
  const meta = {
    run: { awaiting: false, running: true, unread: false },
    done: { awaiting: false, running: false, unread: false },
  };
  const noRead = attentionGroups({ threads, meta, currentId: 'run', readQueue: ['done'], limit: 0 });
  assert.deepEqual(noRead.map((g) => g.key), ['running']);
  assert.deepEqual(noRead[0].items.map((it) => it.thread.id), ['run']);

  const limited = attentionGroups({ threads, meta, currentId: 'run', readQueue: ['gone', 'done'], limit: 1 });
  assert.deepEqual(limited.find((g) => g.key === 'read').items.map((it) => it.thread.id), ['done']);
});
