import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');
const between = (src, start, end) => {
  const a = src.indexOf(start);
  assert.ok(a >= 0, `缺少：${start}`);
  const b = src.indexOf(end, a + start.length);
  assert.ok(b > a, `缺少结束标记：${end}`);
  return src.slice(a, b);
};

test('「加载更早」增量前插并执行窗口裁剪，不再整窗重建', async () => {
  const js = await read('app.js');
  const fn = between(js, 'async function loadEarlierTurns()', 'async function restoreUsageFromServer(');
  assert.doesNotMatch(fn, /rebuildFromThread/);
  assert.match(fn, /prependTurns\(/);
  assert.match(fn, /trimWindowTurns\(/);
  assert.match(fn, /HISTORY_WINDOW_TURNS/);
  assert.match(fn, /dropTurns\(/);
  assert.match(fn, /historyTailTrimmed = true/);
  assert.match(fn, /slimTurns\(kept\)/);
  const prepend = between(js, 'function prependTurns(', 'function dropTurns(');
  assert.match(prepend, /state\.order\.unshift\(\.\.\.addedIds\)/);
  assert.match(prepend, /insertBefore\(node, anchor\)/);
});

test('historyTurns 只存元数据，不再保留原始 turn.items 副本', async () => {
  const js = await read('app.js');
  const sync = between(js, 'function syncHistoryTurns(', 'function windowedEntries(');
  assert.match(sync, /slimTurns\(turns\)/);
  const rebuild = between(js, 'function rebuildFromThread(', 'function historyItemChanged(');
  assert.match(rebuild, /const rawTurns/);
  assert.match(rebuild, /windowedEntries\(rawTurns\)/);
});

test('窗口裁剪会清掉 state、DOM、团队块与 Markdown 缓存', async () => {
  const js = await read('app.js');
  const drop = between(js, 'function dropTurns(', 'async function loadEarlierTurns(');
  assert.match(drop, /state\.items\.delete\(id\)/);
  assert.match(drop, /state\.absorbed\.delete\(itemId\)/);
  assert.match(drop, /artifactCache\.delete\(turnId\)/);
  assert.match(drop, /markdownHtmlCache\.deleteWhere\(/);
  assert.match(drop, /removeMessageNode\(id\)/);
  assert.match(drop, /state\.pendingPaint\.delete\(id\)/);
});

test('裁剪后底部按钮变为「回到最新」，自动同步不合并最新页', async () => {
  const js = await read('app.js');
  const latest = between(js, 'function updateLatest(', '/* ---------------------------------------------------------------- turn rail */');
  assert.match(latest, /historyTailTrimmed/);
  assert.match(latest, /回到最新/);
  const click = between(js, "$('#btn-latest').addEventListener('click'", '});');
  assert.match(click, /resumeThread\(state\.threadId\)/);
  const sync = between(js, 'async function syncActiveThread(', '/* ------------------------------------------------------------------ threads */');
  assert.match(sync, /if \(!state\.historyTailTrimmed\)/);
});

test('后台标签页暂停绘制：只记 pendingPaint，回前台分片补画', async () => {
  const js = await read('app.js');
  const gate = between(js, 'function paintSuspended()', 'function schedulePaint(');
  assert.match(gate, /document\.hidden/);
  const paint = between(js, 'function paintItem(', 'function paintReasoning(');
  assert.match(paint, /paintSuspended\(\)/);
  assert.match(paint, /markPendingPaint\(/);
  const sched = between(js, 'function schedulePaint(', 'function writeStreamingText(');
  assert.match(sched, /paintSuspended\(\)/);
  const flush = between(js, 'function flushPendingPaint()', 'function writeStreamingText(');
  assert.match(flush, /reconcileMessageNodes\(\)/);
  assert.match(flush, /RENDER_FRAME_BUDGET_MS/);
  const visAt = js.lastIndexOf("document.addEventListener('visibilitychange'");
  assert.match(js.slice(visAt), /flushPendingPaint\(\);/);
  const scroll = between(js, 'function scheduleScroll()', 'function updateLatest(');
  assert.match(scroll, /paintSuspended\(\)/);
});

test('提供 window.cdxDiag 只读诊断入口', async () => {
  const js = await read('app.js');
  assert.match(js, /window\.cdxDiag = \(\) => diagSnapshot\(/);
  assert.match(js, /from '\.\/diag\.js'/);
});
