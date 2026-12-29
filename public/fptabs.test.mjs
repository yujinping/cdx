import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { tabHtml, defaultFpTab, orderFpTabs } from './fptabs.js';

test('右栏只剩常驻标签：任何标签都没有关闭按钮', () => {
  for (const kind of ['files', 'changes', 'chat']) {
    const html = tabHtml({ id: kind, kind, title: kind });
    assert.match(html, /class="fp-tab[^"]*\bno-x\b/);
    assert.ok(!html.includes('data-close'), `${kind} 不应有关闭入口`);
    assert.ok(!html.includes('fp-tab-x'), `${kind} 不应有关闭按钮`);
  }
});

test('变更标签没有关闭按钮且保留数量徽标', () => {
  const html = tabHtml({ id: 'changes', kind: 'changes', title: '变更' }, { count: 3 });
  assert.match(html, /class="fp-tab no-x"/);
  assert.ok(!html.includes('data-close'));
  assert.match(html, /class="fp-count">3</);
});

test('右栏固定标签顺序：对话、变更、文件，其它标签接在后面', () => {
  const tabs = [
    { id: 'files', kind: 'files' },
    { id: 'changes', kind: 'changes' },
    { id: 'chat', kind: 'chat' },
    { id: 'zz', kind: 'other' },
  ];
  assert.deepEqual(orderFpTabs(tabs).map((t) => t.id), ['chat', 'changes', 'files', 'zz']);
  assert.deepEqual(tabs.map((t) => t.id), ['files', 'changes', 'chat', 'zz']);
  assert.deepEqual(orderFpTabs(null), []);
});

test('active 标签带选中态与 tabindex', () => {
  const html = tabHtml({ id: 'files', kind: 'files', title: '文件' }, { active: true });
  assert.match(html, /class="fp-tab active no-x"/);
  assert.match(html, /aria-selected="true"/);
  assert.match(html, /tabindex="0"/);
  const idle = tabHtml({ id: 'changes', kind: 'changes', title: '变更' });
  assert.match(idle, /aria-selected="false"/);
  assert.match(idle, /tabindex="-1"/);
});

test('变更标签的数量徽标：0 时隐藏', () => {
  const zero = tabHtml({ id: 'changes', kind: 'changes', title: '变更' }, { count: 0 });
  assert.match(zero, /fp-count" hidden/);
  assert.match(zero, />0<\/span>/);
  const some = tabHtml({ id: 'changes', kind: 'changes', title: '变更' }, { count: 7 });
  assert.match(some, /class="fp-count">7</);
  assert.ok(!some.includes('fp-count" hidden'));
});

test('标题转义', () => {
  const html = tabHtml({ id: 'v1', kind: 'files', title: '<b>&' });
  assert.match(html, /&lt;b&gt;&amp;/);
});

test('defaultFpTab：无已保存偏好时优先选中「文件」，其次「变更」', () => {
  const tabs = [{ id: 'changes' }, { id: 'files' }];
  assert.equal(defaultFpTab(tabs, ''), 'files');
  assert.equal(defaultFpTab([{ id: 'changes' }], ''), 'changes');
  assert.equal(defaultFpTab([{ id: 'x' }, { id: 'y' }], ''), 'x');
  assert.equal(defaultFpTab([], ''), '');
});

test('defaultFpTab：已保存偏好存在时尊重它，不存在时回退默认', () => {
  const tabs = [{ id: 'files' }, { id: 'changes' }];
  assert.equal(defaultFpTab(tabs, 'files'), 'files');
  assert.equal(defaultFpTab(tabs, 'changes'), 'changes');
  assert.equal(defaultFpTab(tabs, 'gone'), 'files');
});

test('启用变更时只有已保存的变更偏好才恢复变更页', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  const start = js.indexOf('function applyChangesTabSetting');
  const end = js.indexOf('\nfunction ', start + 1);
  const block = js.slice(start, end > start ? end : undefined);
  assert.match(block, /if \(restore && LS\.get\('fp-tab'\) === 'changes'\) \{/);
  assert.doesNotMatch(block, /\|\| !LS\.get\('fp-tab'\)/);
});
