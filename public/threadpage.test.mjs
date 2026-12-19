import test from 'node:test';
import assert from 'node:assert/strict';

import {
  turnsPageParams,
  pageTurnsAsc,
  mergeOlderTurns,
  mergeLatestTurns,
  turnCountText,
} from './threadpage.js';

const turn = (id, extra = {}) => ({ id, items: [], ...extra });

test('会话历史尾页请求按 desc 取最近一页，游标只用于更早一页', () => {
  assert.deepEqual(turnsPageParams('t1', null, 40), {
    threadId: 't1', limit: 40, sortDirection: 'desc', itemsView: 'full',
  });
  assert.deepEqual(turnsPageParams('t1', 'cur-2', 40), {
    threadId: 't1', limit: 40, sortDirection: 'desc', itemsView: 'full', cursor: 'cur-2',
  });
});

test('desc 页反转成升序展示，且不修改原响应', () => {
  const page = { data: [turn('3'), turn('2'), turn('1')] };
  assert.deepEqual(pageTurnsAsc(page).map((t) => t.id), ['1', '2', '3']);
  assert.deepEqual(page.data.map((t) => t.id), ['3', '2', '1']);
  assert.deepEqual(pageTurnsAsc(null), []);
  assert.deepEqual(pageTurnsAsc({ data: 'oops' }), []);
});

test('加载更早一页只把新轮次放到前面，按 id 去重且不改输入', () => {
  const current = [turn('3'), turn('4')];
  const older = [turn('1'), turn('2'), turn('3')];
  const merged = mergeOlderTurns(current, older);
  assert.deepEqual(merged.map((t) => t.id), ['1', '2', '3', '4']);
  assert.deepEqual(current.map((t) => t.id), ['3', '4']);
  assert.deepEqual(older.map((t) => t.id), ['1', '2', '3']);
});

test('最新一页与已加载窗口重叠时只补新轮次并更新同 id 轮次', () => {
  const current = [turn('2', { status: 'inProgress' }), turn('3')];
  const latest = [turn('3'), turn('4'), turn('5')];
  const out = mergeLatestTurns(current, latest);
  assert.equal(out.resetWindow, false);
  assert.deepEqual(out.turns.map((t) => t.id), ['2', '3', '4', '5']);
  assert.equal(out.turns[0].status, 'inProgress');
  assert.equal(out.turns[1], latest[0]);
});

test('最新一页与已加载窗口没有重叠时以最新一页为准，避免中间断层', () => {
  const current = [turn('1'), turn('2')];
  const latest = [turn('8'), turn('9'), turn('10')];
  const out = mergeLatestTurns(current, latest);
  assert.equal(out.resetWindow, true);
  assert.deepEqual(out.turns.map((t) => t.id), ['8', '9', '10']);
});

test('空窗口或空最新页的合并保持安全', () => {
  const latest = [turn('1'), turn('2')];
  assert.deepEqual(mergeLatestTurns([], latest), { turns: latest, resetWindow: true });
  const current = [turn('1')];
  assert.deepEqual(mergeLatestTurns(current, []), { turns: current, resetWindow: false });
});

test('轮次计数在还有更早页时带加号，没有时保持纯数字', () => {
  assert.equal(turnCountText(0, true), '');
  assert.equal(turnCountText(40, true), '40+');
  assert.equal(turnCountText(80, false), '80');
});

test('窗口上限：超过 120 轮从最新（尾部）裁，保留正在看的旧端', async () => {
  const { HISTORY_WINDOW_TURNS, trimWindowTurns } = await import('./threadpage.js');
  assert.equal(HISTORY_WINDOW_TURNS, 120);
  const turns = Array.from({ length: 161 }, (_, i) => turn('t' + (i + 1)));
  const res = trimWindowTurns(turns, { limit: 120 });
  assert.equal(res.turns.length, 120);
  assert.equal(res.turns[0].id, 't1');
  assert.equal(res.turns[119].id, 't120');
  assert.deepEqual(res.trimmed.map((t) => t.id), turns.slice(120).map((t) => t.id));
  // 不修改入参
  assert.equal(turns.length, 161);
  // 未超限原样返回
  const small = trimWindowTurns(turns.slice(0, 100), { limit: 120 });
  assert.equal(small.turns.length, 100);
  assert.deepEqual(small.trimmed, []);
});

test('窗口上限：运行中或活跃轮次落在裁剪区时一轮也不裁', async () => {
  const { trimWindowTurns } = await import('./threadpage.js');
  const turns = Array.from({ length: 130 }, (_, i) => turn('t' + (i + 1)));
  const running = trimWindowTurns(turns, { limit: 120, running: true });
  assert.equal(running.turns.length, 130);
  assert.deepEqual(running.trimmed, []);
  const active = trimWindowTurns(turns, { limit: 120, activeTurnId: 't129' });
  assert.equal(active.turns.length, 130);
  assert.deepEqual(active.trimmed, []);
  // 活跃轮次不在裁剪区（窗口内）时照常裁
  const oldActive = trimWindowTurns(turns, { limit: 120, activeTurnId: 't50' });
  assert.equal(oldActive.turns.length, 120);
  assert.equal(oldActive.trimmed.length, 10);
});

test('slimTurns 只保留轮次元数据，不再持有条目正文', async () => {
  const { slimTurns } = await import('./threadpage.js');
  const raw = [
    { id: 't1', status: 'completed', items: [{ id: 'i1', text: 'x'.repeat(10000) }] },
    { id: 't2', status: 'inProgress', items: [] },
    { status: 'completed', items: [] },
  ];
  const slim = slimTurns(raw);
  assert.deepEqual(slim, [
    { id: 't1', status: 'completed' },
    { id: 't2', status: 'inProgress' },
  ]);
  assert.equal(slim[0].items, undefined);
  assert.deepEqual(slimTurns(null), []);
});
