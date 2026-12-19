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

test('错误条统一显示失败原因、关闭与可重试入口', async () => {
  const html = await read('index.html');
  for (const id of ['error-banner', 'error-banner-text', 'error-banner-retry', 'error-banner-close']) {
    assert.match(html, new RegExp(`id="${id}"`));
  }
  const js = await read('app.js');
  assert.match(js, /function showErrorBanner\(/);
  assert.match(js, /function hideErrorBanner\(/);
  assert.match(js, /function reportOperationError\(/);
  const retry = between(js, 'function retryErrorBanner(', 'function reportOperationError(');
  assert.match(retry, /errorBannerState/);
  assert.match(js, /error-banner-close/);
  assert.match(js, /error-banner-retry/);
});

test('读取会话、加载更早和发送失败进错误条，成功或切会话后清理', async () => {
  const js = await read('app.js');
  const resume = between(js, 'async function resumeThread(', 'function newThread(');
  assert.match(resume, /reportOperationError\(err/);
  assert.match(resume, /hideErrorBanner\('resume'\)/);
  assert.match(resume, /hideErrorBanner\(\)/);
  const history = between(js, 'async function loadEarlierTurns()', 'async function restoreUsageFromServer(');
  assert.match(history, /reportOperationError\(err/);
  assert.match(history, /hideErrorBanner\('history'\)/);
  const send = between(js, 'async function startTurn(', 'function maybeSendQueued(');
  assert.match(send, /reportOperationError\(err/);
  assert.match(send, /hideErrorBanner\('send'\)/);
  const esc = between(js, "// global shortcuts\n  document.addEventListener('keydown'", "document.addEventListener('visibilitychange'");
  assert.match(esc, /error-banner/);
  assert.match(esc, /hideErrorBanner/);
});
