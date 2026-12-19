import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('会话文件变更改读服务端全量聚合，不再扫已加载历史', async () => {
  const js = await read('app.js');
  assert.match(js, /api\/thread-changes\?threadId=/);
  assert.doesNotMatch(js, /collectAllSessionChanges/);
  const render = js.slice(js.indexOf('function renderSessionChanges('), js.indexOf('function gitRow('));
  assert.match(render, /prefetchThreadChanges\(state\.threadId, \{ force: true \}\)/);
  assert.match(render, /currentSessionChanges\(\)/);
});

test('未落库的流式 fileChange 按路径合并覆盖服务端结果', async () => {
  const js = await read('app.js');
  const merge = js.slice(js.indexOf('function mergeSessionChanges('), js.indexOf('function currentSessionChanges('));
  assert.match(merge, /liveSessionChanges\(\)/);
  assert.match(merge, /map\.set\(c\.path, c\)/);
  const live = js.slice(js.indexOf('function liveSessionChanges('), js.indexOf('function mergeSessionChanges('));
  assert.match(live, /collectChanges\(state\.order, state\.items\)/);
  const pathSet = js.slice(js.indexOf('function sessionPathSet('), js.indexOf('function renderGitChanges('));
  assert.match(pathSet, /currentSessionChanges\(\)/);
});

test('切会话后按任务表预取文件变更', async () => {
  const js = await read('app.js');
  const resume = js.slice(js.indexOf('async function resumeThread('), js.indexOf('function newThread('));
  assert.match(resume, /prefetchThreadChanges\(id\)/);
});
