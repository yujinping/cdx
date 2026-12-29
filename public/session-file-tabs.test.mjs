import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { convoTabHtml, convoTabAfterClose } from './convo-tabs.js';

const html = await readFile(new URL('./index.html', import.meta.url), 'utf8');
const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');

function between(source, start, end) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `缺少 ${start}`);
  const tail = source.indexOf(end, at + start.length);
  assert.ok(tail > at, `缺少 ${end}`);
  return source.slice(at, tail);
}

function fnBlock(source, name) {
  const at = source.indexOf(`function ${name}(`);
  assert.ok(at >= 0, `缺少 ${name}`);
  const tail = source.indexOf('\nfunction ', at + 1);
  return source.slice(at, tail < 0 ? undefined : tail);
}

test('文件标签：role=tab + 文件名 + 独立关闭按钮，不按钮套按钮', () => {
  const out = convoTabHtml(
    { id: 'view:/w/app.js', kind: 'view', title: 'app.js', path: '/w/app.js' },
    { active: true },
  );
  assert.match(out, /^<div /);
  assert.match(out, /class="[^"]*agent-tab[^"]*is-active/);
  assert.match(out, /role="tab"/);
  assert.match(out, /aria-selected="true"/);
  assert.match(out, /data-act="tab-file"/);
  assert.match(out, /data-id="view:\/w\/app\.js"/);
  assert.match(out, /data-close="view:\/w\/app\.js"/);
  assert.match(out, /aria-label="关闭 app\.js"/);
  assert.match(out, />app\.js</);
  assert.doesNotMatch(out, /<button[^>]*>[^<]*<button/);

  const idle = convoTabHtml({ id: 'diff:a.js', kind: 'diff', title: 'a.js', path: 'a.js' });
  assert.match(idle, /class="[^"]*agent-tab/);
  assert.doesNotMatch(idle, /is-active/);
  assert.match(idle, /aria-selected="false"/);
  assert.match(idle, /data-close="diff:a\.js"/);
});

test('关闭后的邻居：后一个优先，其次前一个，没有就空', () => {
  assert.equal(convoTabAfterClose([{ id: 'b' }], 0), 'b');
  assert.equal(convoTabAfterClose([{ id: 'a' }], 1), 'a');
  assert.equal(convoTabAfterClose([{ id: 'b' }, { id: 'c' }], 1), 'c');
  assert.equal(convoTabAfterClose([], 0), '');
  assert.equal(convoTabAfterClose(null, 0), '');
});

test('会话 tab 栏在「产物」之后追加可关闭文件标签', () => {
  const paint = between(js, 'function paintAgentTabs()', 'function ensureTaskMenu()');
  assert.match(paint, /convoTabs\.list/);
  assert.match(paint, /convoTabHtml\(/);
  assert.match(paint, /box\.innerHTML = chatTab \+ artTab \+/);
});

test('文件标签点击、✕、中键、右键接线', () => {
  const bind = fnBlock(js, 'bindAgentTabs');
  assert.match(bind, /\[data-close\]/);
  assert.match(bind, /closeConvoTab\(/);
  assert.match(bind, /tab-file/);
  assert.match(bind, /activateConvoTab\(/);
  assert.match(bind, /auxclick/);
  assert.match(bind, /fileTabPath\(convoTabById/);
  assert.match(bind, /fileMenuItems\(path, \{ terminal: true \}\)/);
  assert.doesNotMatch(bind, /activateConvoTab\([^)]*\)[\s\S]{0,40}closeConvoTab/);
});

test('文件预览与改动预览都开在会话区标签里，不再要求右栏打开', () => {
  const view = fnBlock(js, 'openFileViewTab');
  assert.doesNotMatch(view, /openFilePanel/);
  assert.match(view, /convoTabs\.list/);
  assert.match(view, /activateConvoTab\(/);

  const diff = fnBlock(js, 'openDiffTab');
  assert.doesNotMatch(diff, /openFilePanel/);
  assert.match(diff, /convoTabs\.list/);
  assert.match(diff, /activateConvoTab\(/);
});

test('关闭当前文件标签按邻居规则切换，否则回到会话', () => {
  const close = fnBlock(js, 'closeConvoTab');
  assert.match(close, /convoTabAfterClose\(/);
  assert.match(close, /activateConvoTab\(/);
  assert.match(close, /setConvoView\('chat'\)/);
});

test('内容区四视图互斥：#file-view 随 convoView.mode 的 file 切换', () => {
  const apply = between(js, 'function applyConvoView()', 'function setConvoView(');
  assert.match(apply, /const file = convoView\.mode === 'file'/);
  assert.match(apply, /#file-view/);
  assert.match(apply, /showFilePane\(/);
  const set = fnBlock(js, 'setConvoView');
  assert.match(set, /mode === 'file'/);
  assert.match(set, /activeConvoTab\(\)|convoTabById\(convoView\.fileId\)/);
});

test('index.html：#file-view 在会话区内、含预览与改动两个 pane；右栏不再有它们', () => {
  const main = between(html, '<div class="convo-main">', '<div id="turn-rail"');
  assert.match(main, /id="file-view"/);
  assert.match(main, /id="fp-pane-view"/);
  assert.match(main, /id="fp-pane-diff"/);
  const panel = between(html, '<aside id="filepanel"', '</aside>');
  assert.doesNotMatch(panel, /id="fp-pane-view"/);
  assert.doesNotMatch(panel, /id="fp-pane-diff"/);
});

test('右栏不再处理预览 / 改动标签（showFpPane 只剩常驻页）', () => {
  const pane = fnBlock(js, 'showFpPane');
  assert.doesNotMatch(pane, /fp-pane-view/);
  assert.doesNotMatch(pane, /fp-pane-diff/);
  assert.doesNotMatch(js, /function closeFpTab\(/);
  assert.doesNotMatch(js, /function refreshActiveFpTab[\s\S]{0,400}(loadFileViewTab|loadDiffTab)/);
});

test('CSS：会话区文件标签可关闭，tab 栏可横向滚动，#file-view 撑满主栏', () => {
  assert.match(css, /\.agent-tab-x\b/);
  assert.match(css, /\.file-view\b|#file-view\b/);
  assert.match(css, /\.agent-tabs\s*\{[^}]*overflow-x:\s*auto/);
});
