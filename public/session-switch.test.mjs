import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function between(source, start, end) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `缺少 ${start}`);
  const tail = source.indexOf(end, at + start.length);
  assert.ok(tail > at, `缺少 ${end}`);
  return source.slice(at, tail);
}

test('切换会话只取最近一页，不再全量翻页', async () => {
  const js = await read('app.js');
  assert.match(js, /from '\.\/threadpage\.js'/);
  assert.match(js, /turnsPageParams/);
  assert.doesNotMatch(js, /function fetchThreadHistory/);
  const resume = between(js, 'async function resumeThread(', 'function newThread(');
  assert.match(resume, /turnsPageParams\(id, null, HISTORY_PAGE_TURNS\)/);
  assert.match(resume, /thread\/turns\/list/);
  assert.doesNotMatch(resume, /fetchThreadHistory/);
});

test('切换立即选中目标并防止旧请求覆盖新选择', async () => {
  const js = await read('app.js');
  const resume = between(js, 'async function resumeThread(', 'function newThread(');
  assert.match(resume, /const seq = \+\+resumeSeq/);
  assert.match(resume, /AbortController/);
  assert.match(resume, /state\.switchingTo = id/);
  assert.match(resume, /paintSwitching\(\)/);
  assert.match(resume, /seq !== resumeSeq/);
  assert.match(resume, /state\.switchingTo = null/);
});

test('自动同步只取最新一页并按 id 增量合并', async () => {
  const js = await read('app.js');
  const sync = between(js, 'async function syncActiveThread(', '/* ------------------------------------------------------------------ threads */');
  assert.match(sync, /thread\/read/);
  assert.match(sync, /turnsPageParams\(tid, null, HISTORY_PAGE_TURNS\)/);
  assert.match(sync, /mergeLatestTurns/);
  assert.match(sync, /mergeFromThread/);
  assert.doesNotMatch(sync, /fetchThreadHistory/);
  const merge = between(js, 'function mergeFromThread(', 'function mergeItem(');
  assert.doesNotMatch(merge, /innerHTML\s*=\s*''/);
});

test('加载更早按 cursor 取一页，按钮由 historyCursor 决定', async () => {
  const js = await read('app.js');
  const load = between(js, 'async function loadEarlierTurns(', 'function rebuildFromThread(');
  assert.match(load, /turnsPageParams\(tid, cursor, HISTORY_PAGE_TURNS\)/);
  assert.match(load, /mergeOlderTurns/);
  assert.match(load, /page\??\.nextCursor/);
  const html = between(js, 'function loadEarlierHtml(', 'function rebuildFromThread(');
  assert.match(html, /state\.historyCursor/);
  assert.doesNotMatch(html, /historyStart/);
  assert.match(js, /loadEarlierTurns\(\)/);
});

test('首屏分片渲染先出尾部回合，不再一次同步画满 40 轮', async () => {
  const js = await read('app.js');
  const rebuild = between(js, 'function rebuildFromThread(', 'function mergeFromThread(');
  assert.match(rebuild, /progressive/);
  assert.match(rebuild, /RENDER_FRAME_BUDGET_MS/);
  assert.match(rebuild, /requestAnimationFrame|yieldForRender/);
});

test('轮次在还有更早页时显示加号', async () => {
  const js = await read('app.js');
  assert.match(js, /turnCountText\(/);
  assert.match(js, /state\.historyCursor/);
  const count = between(js, 'function updateTurnCount()', 'function syncHistoryTurns(');
  assert.match(count, /turnCountText/);
  const tabs = between(js, 'function paintAgentTabs()', 'function ensureTaskMenu()');
  assert.match(tabs, /turnCountText/);
});

test('切换选中态与延迟进度条样式存在，且不阻断点击', async () => {
  const css = await read('style.css');
  assert.match(css, /\.thread-item\.switching/);
  assert.match(css, /\.convo-main\.switching::before/);
  assert.match(css, /\.15s|150ms/);
  assert.match(css, /pointer-events:\s*none/);
  assert.match(css, /prefers-reduced-motion/);
});

test('使用说明不再声称恢复会话要加载完整历史', async () => {
  const doc = await read('../docs/usage.md');
  assert.doesNotMatch(doc, /恢复会话时通过分页接口（`thread\/turns\/list`）加载完整历史/);
  assert.match(doc, /最近一页|按需/);
});
