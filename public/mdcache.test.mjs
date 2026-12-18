import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { createLruCache, markdownCacheKey } from './mdcache.js';

test('缓存键包含 item id、内容长度与状态/阶段', () => {
  assert.equal(markdownCacheKey('item-1', 'hello', 'commentary'), 'item-1:5:commentary');
  assert.equal(markdownCacheKey('item-1', 'hello!', 'commentary'), 'item-1:6:commentary');
  assert.equal(markdownCacheKey('item-1', 'hello', ''), 'item-1:5:');
  assert.notEqual(markdownCacheKey('a', 'xxx'), markdownCacheKey('b', 'xxx'));
  assert.equal(markdownCacheKey(undefined, null), ':0:');
});

test('LRU 命中刷新最近使用，超限淘汰最久未用项', () => {
  const cache = createLruCache(3);
  cache.set('a', 'A');
  cache.set('b', 'B');
  cache.set('c', 'C');
  assert.equal(cache.get('a'), 'A'); // a 变成最新
  cache.set('d', 'D'); // 淘汰 b
  assert.equal(cache.has('b'), false);
  assert.equal(cache.has('a'), true);
  assert.equal(cache.has('c'), true);
  assert.equal(cache.has('d'), true);
  assert.equal(cache.size, 3);
});

test('重复写入同一键不会撑大缓存，并刷新最近使用', () => {
  const cache = createLruCache(2);
  cache.set('a', 'A1');
  cache.set('b', 'B');
  cache.set('a', 'A2');
  cache.set('c', 'C');
  assert.equal(cache.get('a'), 'A2');
  assert.equal(cache.has('b'), false);
  assert.equal(cache.size, 2);
});

test('默认上限为 300，默认参数构造也可用', () => {
  const cache = createLruCache();
  assert.equal(cache.limit, 300);
  for (let i = 0; i < 320; i++) cache.set('k' + i, i);
  assert.equal(cache.size, 300);
  assert.equal(cache.has('k0'), false);
  assert.equal(cache.has('k319'), true);
});

test('app.js 的完成态消息通过 LRU 复用 Markdown HTML', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /from '\.\/mdcache\.js'/);
  assert.match(js, /createLruCache\(300\)/);
  const paint = js.slice(js.indexOf('function paintItem('), js.indexOf('function paintReasoning('));
  assert.match(paint, /markdownHtml\(/);
  assert.doesNotMatch(paint, /body\.innerHTML = renderMarkdown\(text\)/);
});
