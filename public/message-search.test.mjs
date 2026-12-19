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

test('会话内搜索走服务端全文接口并做 200ms 防抖', async () => {
  const html = await read('index.html');
  for (const id of ['msg-search', 'msg-search-input', 'msg-search-count', 'msg-search-results', 'msg-search-close']) {
    assert.match(html, new RegExp(`id="${id}"`));
  }
  const js = await read('app.js');
  const fn = between(js, 'function scheduleMsgSearch(', 'async function runMsgSearch(');
  assert.match(fn, /200/);
  assert.match(js, /'\/api\/thread-search\?threadId='/);
  assert.match(js, /'&q='/);
  assert.match(js, /'&limit=50'/);
  const req = between(js, 'async function runMsgSearch(', 'function paintMsgSearchResults(');
  assert.match(req, /available === false/);
  assert.match(req, /matches/);
});

test('Cmd/Ctrl+F 只在非输入焦点打开搜索条', async () => {
  const js = await read('app.js');
  const editable = between(js, 'function isEditableTarget(', 'function openMsgSearch(');
  assert.match(editable, /textarea/);
  assert.match(editable, /contentEditable|contenteditable/);
  const at = js.indexOf("e.key.toLowerCase() === 'f'");
  assert.ok(at > 0);
  const around = js.slice(Math.max(0, at - 300), at + 260);
  assert.match(around, /isEditableTarget/);
  assert.match(around, /preventDefault\(\)/);
  assert.match(around, /openMsgSearch\(\)/);
});

test('点击搜索结果可在当前窗口、更早页或重置后的窗口中定位', async () => {
  const js = await read('app.js');
  const fn = between(js, 'async function jumpToSearchMatch(', 'function openMsgSearch(');
  assert.match(fn, /scrollIntoView/);
  assert.match(fn, /classList\.add\('flash'\)/);
  assert.match(fn, /loadEarlierTurns\(/);
  assert.match(fn, /resumeThread\(/);
  assert.match(fn, /较早位置/);
});
