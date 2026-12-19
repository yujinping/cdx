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

test('回合完成时记录未读并同步标题与 favicon', async () => {
  const js = await read('app.js');
  assert.match(js, /doneUnread:\s*new Set\(\)/);
  const fn = between(js, 'function updateTitle() {', 'const SEND_ICON');
  assert.match(fn, /state\.doneUnread\.size/);
  assert.match(fn, /●/);
  assert.match(fn, /· CDX`/);
  assert.match(fn, /updateFavicon\(\)/);
  const mark = between(js, 'function markDoneUnread(', 'function clearDoneUnread(');
  assert.match(mark, /state\.doneUnread\.add\(/);
  assert.match(mark, /updateTitle\(\)/);
  const clear = between(js, 'function clearDoneUnread(', 'function maybeNotifyCompletion(');
  assert.match(clear, /state\.doneUnread\.delete\(/);
  const done = between(js, "case 'turn/completed': {", "case 'item/started':");
  assert.match(done, /document\.hidden \|\| !current/);
  assert.match(done, /markDoneUnread\(p\.threadId\)/);
  assert.match(done, /maybeNotifyCompletion\(p\.threadId, t\)/);
  const visAt = js.lastIndexOf("document.addEventListener('visibilitychange'");
  assert.match(js.slice(visAt), /clearDoneUnread\(state\.threadId\)/);
});

test('后台完成可按设置在隐藏页发桌面通知', async () => {
  const js = await read('app.js');
  const fn = between(js, 'function maybeNotifyCompletion(', 'function notifyEnabled(');
  assert.match(fn, /document\.hidden/);
  assert.match(fn, /Notification/);
  assert.match(fn, /tag:\s*tid/);
  assert.match(fn, /resumeThread\(tid/);
  const html = await read('index.html');
  assert.match(html, /id="settings-notify"/);
  const svg = await read('favicon-attention.svg');
  assert.match(svg, /<svg/);
  assert.match(js, /favicon-attention\.svg/);
});
