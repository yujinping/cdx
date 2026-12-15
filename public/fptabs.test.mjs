import test from 'node:test';
import assert from 'node:assert/strict';

import { tabHtml, tabClosable, defaultFpTab } from './fptabs.js';

test('文件树标签不可关闭：没有关闭按钮', () => {
  assert.equal(tabClosable('files'), false);
  assert.equal(tabClosable('diff'), true);
  assert.equal(tabClosable('view'), true);
  assert.equal(tabClosable('changes'), true);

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

test('defaultFpTab：无已保存偏好时优先选中「变更」，其次「文件」', () => {
  const tabs = [{ id: 'files' }, { id: 'changes' }];
  assert.equal(defaultFpTab(tabs, ''), 'changes');
  assert.equal(defaultFpTab([{ id: 'files' }], ''), 'files');
  assert.equal(defaultFpTab([{ id: 'x' }, { id: 'y' }], ''), 'x');
  assert.equal(defaultFpTab([], ''), '');
});

test('defaultFpTab：已保存偏好存在时尊重它，不存在时回退默认', () => {
  const tabs = [{ id: 'files' }, { id: 'changes' }];
  assert.equal(defaultFpTab(tabs, 'files'), 'files');
  assert.equal(defaultFpTab(tabs, 'changes'), 'changes');
  assert.equal(defaultFpTab(tabs, 'gone'), 'changes');
});
