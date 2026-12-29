import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('右栏有对话占位页，且在文件页之前', async () => {
  const html = await read('index.html');
  assert.match(html, /id="fp-pane-chat" class="fp-pane fp-pane-chat" role="tabpanel" aria-label="对话" hidden/);
  assert.ok(html.indexOf('id="fp-pane-chat"') < html.indexOf('id="fp-pane-files"'));
});

test('横屏样式：两列网格与右栏常驻', async () => {
  const css = await read('style.css');
  assert.match(css, /--lp-dock-w:\s*clamp\(300px,\s*38vw,\s*340px\)/);
  assert.match(css, /html\[data-layout="phone-landscape"\] #app\s*\{[^}]*grid-template-columns:\s*minmax\(0,\s*1fr\) var\(--lp-dock-w\)/);
  assert.match(css, /html\[data-layout="phone-landscape"\] #filepanel\s*\{[^}]*position:\s*relative/);
});

test('横屏隐藏右栏关闭/切换入口，避免输入区一起消失', async () => {
  const css = await read('style.css');
  for (const sel of ['#btn-files', '#fp-close', '.resizer', '#btn-collapse']) {
    const at = css.indexOf(`html[data-layout="phone-landscape"] ${sel}`);
    assert.ok(at >= 0, `${sel} 缺少横屏规则`);
    assert.match(css.slice(at, at + 260), /display:\s*none/);
  }
});

test('对话页输入区纵向撑满，且只在该页隐藏工具栏', async () => {
  const css = await read('style.css');
  assert.match(css, /#fp-pane-chat #composer-wrap\s*\{[^}]*flex:\s*1/);
  assert.match(css, /#fp-pane-chat #input\s*\{[^}]*flex:\s*1 1 0/);
  assert.match(css, /body\.fp-chat \.fp-actions\s*\{\s*display:\s*none/);
});

test('app.js 有横屏进入/退出与幂等媒体查询', async () => {
  const js = await read('app.js');
  assert.match(js, /PHONE_LANDSCAPE_MQ/);
  assert.match(js, /function enterPhoneLandscape\(/);
  assert.match(js, /function exitPhoneLandscape\(/);
  assert.match(js, /function applyPhoneLandscape\(/);
  assert.match(js, /phoneLandscapeMode\.active/);
  assert.match(js, /#fp-pane-chat/);
});

test('chat 标签不写入 fp-tab 持久化', async () => {
  const js = await read('app.js');
  assert.match(js, /if \(persist && tab\.kind !== 'chat'\) LS\.set\('fp-tab', tab\.id\)/);
});
