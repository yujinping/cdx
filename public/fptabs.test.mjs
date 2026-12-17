import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { tabHtml, tabClosable, defaultFpTab } from './fptabs.js';
import * as fpTabRules from './fptabs.js';

test('常驻标签不可关闭：没有关闭按钮', () => {
  assert.equal(tabClosable('files'), false);
  assert.equal(tabClosable('diff'), true);
  assert.equal(tabClosable('view'), true);
  assert.equal(tabClosable('changes'), false);

  const html = tabHtml({ id: 'files', kind: 'files', title: '文件' });
  assert.match(html, /data-activate="files"/);
  assert.match(html, /class="fp-tab no-x"/);
  assert.ok(!html.includes('data-close'));
  assert.ok(!html.includes('fp-tab-x'));
});

test('对话标签常驻且不可关闭', () => {
  assert.equal(tabClosable('chat'), false);
  const html = tabHtml({ id: 'chat', kind: 'chat', title: '对话' }, { active: true });
  assert.match(html, /data-activate="chat"/);
  assert.match(html, /class="fp-tab active no-x"/);
  assert.ok(!html.includes('data-close'));
  assert.ok(!html.includes('fp-tab-x'));
});

test('变更标签没有关闭按钮且保留数量徽标', () => {
  const html = tabHtml({ id: 'changes', kind: 'changes', title: '变更' }, { count: 3 });
  assert.match(html, /class="fp-tab no-x"/);
  assert.ok(!html.includes('data-close'));
  assert.ok(!html.includes('fp-tab-x'));
  assert.match(html, /class="fp-count">3</);
});

test('预览和差异标签排在固定标签之后，变更位于文件左边', () => {
  assert.equal(typeof fpTabRules.orderFpTabs, 'function');
  const tabs = [
    { id: 'view:1', kind: 'view' },
    { id: 'files', kind: 'files' },
    { id: 'diff:1', kind: 'diff' },
    { id: 'changes', kind: 'changes' },
    { id: 'chat', kind: 'chat' },
    { id: 'view:2', kind: 'view' },
  ];
  assert.deepEqual(fpTabRules.orderFpTabs(tabs).map((t) => t.id), [
    'chat', 'changes', 'files', 'view:1', 'diff:1', 'view:2',
  ]);
  assert.deepEqual(tabs.map((t) => t.id), ['view:1', 'files', 'diff:1', 'changes', 'chat', 'view:2']);
});

test('没有变更标签时，预览仍排在文件标签后', () => {
  assert.equal(typeof fpTabRules.orderFpTabs, 'function');
  const tabs = [
    { id: 'view:1', kind: 'view' },
    { id: 'chat', kind: 'chat' },
    { id: 'files', kind: 'files' },
  ];
  assert.deepEqual(fpTabRules.orderFpTabs(tabs).map((t) => t.id), ['chat', 'files', 'view:1']);
});

test('预览标签有带标题的关闭按钮', () => {
  const html = tabHtml({ id: 'v1', kind: 'view', title: 'app.js' });
  assert.match(html, /data-close="v1"/);
  assert.match(html, /title="关闭 app\.js"/);
  assert.match(html, /aria-label="关闭 app\.js"/);
});

test('active 标签带选中态与 tabindex', () => {
  const html = tabHtml({ id: 'v1', kind: 'view', title: 'a' }, { active: true });
  assert.match(html, /class="fp-tab active"/);
  assert.match(html, /aria-selected="true"/);
  assert.match(html, /tabindex="0"/);
  const idle = tabHtml({ id: 'v2', kind: 'view', title: 'b' });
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
  const html = tabHtml({ id: 'v1', kind: 'view', title: '<b>&' });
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
