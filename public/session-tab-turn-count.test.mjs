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

test('轮次口径统一为 max(历史轮数, 当前轮次)', async () => {
  const js = await read('app.js');
  const block = between(js, 'function sessionTurnCount()', 'function updateTurnCount()');
  assert.match(block, /state\.historyTurns/);
  assert.match(block, /turnGroups\(\)\.length/);
  assert.match(block, /Math\.max\(/);
});

test('会话标签输出 agent-tab-count，0 轮隐藏', async () => {
  const js = await read('app.js');
  const paint = between(js, 'function paintAgentTabs()', 'function ensureTaskMenu()');
  assert.match(paint, /sessionTurnCount\(\)/);
  assert.match(paint, /class="agent-tab-count"/);
  assert.match(paint, /hidden/);
});

test('updateTurnCount 同时原位同步分支栏与会话标签数字', async () => {
  const js = await read('app.js');
  const fn = between(js, 'function updateTurnCount()', 'function syncHistoryTurns(');
  assert.match(fn, /sessionTurnCount\(\)/);
  assert.match(fn, /#stat-turns/);
  assert.match(fn, /tab-main/);
  assert.match(fn, /agent-tab-count/);
  assert.match(fn, /textContent/);
  assert.match(fn, /hidden/);
});
