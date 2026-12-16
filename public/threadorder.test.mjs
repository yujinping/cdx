import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  mergeThreadRecord,
  normalizeThreads,
  orderThreads,
  threadActivityTime,
} from './threadorder.js';

test('最近更新按活动时间排序，没有时间的新会话靠临时创建时间置顶', () => {
  const threads = [
    { id: 'old', updatedAt: 10 },
    { id: 'new', createdAt: 30 },
    { id: 'middle', updatedAt: 20 },
  ];
  assert.deepEqual(orderThreads(threads, 'updated', (thread) => thread.id).map((thread) => thread.id), ['new', 'middle', 'old']);
  assert.equal(threadActivityTime(threads[1]), 30);
});

test('按标题模式服从标题排序，不强行把新会话放第一', () => {
  const threads = [
    { id: 'z', name: 'Alpha', createdAt: 99 },
    { id: 'a', name: 'Zulu', createdAt: 1 },
  ];
  assert.deepEqual(orderThreads(threads, 'name', (thread) => thread.name).map((thread) => thread.id), ['z', 'a']);
});

test('相同时间保留服务端顺序，没有时间的两项也不伪造当前时间', () => {
  const threads = [{ id: 'a' }, { id: 'b' }, { id: 'c', updatedAt: 22 }, { id: 'd', updatedAt: 22 }];
  assert.deepEqual(orderThreads(threads, 'updated', (thread) => thread.id).map((thread) => thread.id), ['c', 'd', 'a', 'b']);
});

test('合并同 id 会话保留标题和字段，却不把较新的活动时间回退', () => {
  const merged = mergeThreadRecord(
    { id: 'a', name: '已有标题', updatedAt: 30, createdAt: 20 },
    { id: 'a', name: '', preview: '新预览', updatedAt: 10 },
  );
  assert.equal(merged.name, '已有标题');
  assert.equal(merged.preview, '新预览');
  assert.equal(merged.updatedAt, 30);
  assert.equal(merged.createdAt, 20);
});

test('即使列表重复包含同 id，也只留下一个合并后的会话', () => {
  const threads = normalizeThreads([
    { id: 'a', name: '旧名', updatedAt: 10 },
    { id: 'b', updatedAt: 5 },
    { id: 'a', name: '新名', updatedAt: 20 },
  ]);
  assert.equal(threads.length, 2);
  assert.equal(threads.find((thread) => thread.id === 'a').name, '新名');
  assert.equal(threads.find((thread) => thread.id === 'a').updatedAt, 20);
});

test('工作区列表把当前排序方式交给统一排序器', () => {
  const js = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /workspaceThreadView\(candidates,\s*\{[\s\S]*?sort: state\.sort,[\s\S]*?labelOf: threadLabel/);
  assert.match(js, /allThreads:\s*orderThreads\(candidates, state\.sort, threadLabel\)/);
});
