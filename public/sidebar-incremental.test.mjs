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

test('侧栏重绘按节点键增量替换，不再整棵 innerHTML 重建', async () => {
  const js = await read('app.js');
  assert.match(js, /rowKey[^}]*diffRows[^}]*treeFlatten|\{[^}]*diffRows[^}]*\} from '\.\/wstree\.js'/);
  const fn = between(js, 'function paintWorkspaces() {', 'function attentionItemHtml(');
  assert.match(fn, /diffRows\(/);
  assert.match(fn, /outerHTML = row\.html/);
  assert.doesNotMatch(fn, /box\.innerHTML = wsTree\.map/);
  assert.match(fn, /maybeLoadMoreThreads\(\);/);
});

test('侧栏重绘用 rAF 合并同帧多次调用', async () => {
  const js = await read('app.js');
  const sched = between(js, 'function schedulePaintWorkspaces()', 'function paintWorkspaces() {');
  assert.match(sched, /wsPaintRaf/);
  assert.match(sched, /requestAnimationFrame\(/);
  assert.match(sched, /paintSuspended\(\)/);
  const calls = js.match(/schedulePaintWorkspaces\(\);/g) || [];
  assert.ok(calls.length >= 20, `调用点太少: ${calls.length}`);
});

test('隐藏标签页不做全局 UI 绘制，回前台补一次', async () => {
  const js = await read('app.js');
  const header = between(js, 'function paintHeader() {', 'function updateTitle(');
  assert.match(header, /paintSuspended\(\)/);
  const status = between(js, 'function updateStatus() {', 'function scrollToBottom(');
  assert.match(status, /paintSuspended\(\)/);
  const at = js.lastIndexOf("document.addEventListener('visibilitychange'");
  assert.ok(at >= 0);
  const vis = js.slice(at, js.indexOf('refreshPending().catch', at));
  assert.match(vis, /flushPendingPaint\(\)/);
  assert.match(vis, /state\.uiDirty/);
  assert.match(vis, /paintWorkspaces\(\)/);
  assert.match(vis, /paintHeader\(\)/);
  assert.match(vis, /updateStatus\(\)/);
});
