import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { tabHtml } from './fptabs.js';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function block(css, selector) {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const m = css.match(new RegExp('(?:^|\\n)' + escaped + '\\s*\\{([^}]*)\\}'));
  assert.ok(m, `缺少 ${selector} 规则`);
  return m[1];
}

test('会话与右栏标签共用同一条底部指示器', async () => {
  const css = await read('style.css');
  const shared = css.match(/\.agent-tab::after,\s*\.fp-tab::after\s*\{([\s\S]*?)\n\}/);
  assert.ok(shared, '缺少共享 tab 指示器规则');
  assert.match(shared[1], /left:\s*8px/);
  assert.match(shared[1], /right:\s*8px/);
  assert.match(shared[1], /bottom:\s*0/);
  assert.match(shared[1], /height:\s*3px/);
  assert.match(shared[1], /background:\s*var\(--accent\)/);
  assert.match(css, /\.agent-tab\.is-active::after,\s*\.fp-tab\.active::after\s*\{[\s\S]*?opacity:\s*1/);
});

test('右栏标签选中态去掉整块底色，改用文字提亮与指示器', async () => {
  const css = await read('style.css');
  assert.match(block(css, '.fp-tab'), /position:\s*relative/);
  const active = block(css, '.fp-tab.active');
  assert.match(active, /color:\s*var\(--text\)/);
  assert.doesNotMatch(active, /background/);
  assert.doesNotMatch(css, /:root\[data-theme="light"\] \.fp-tab\.active\s*\{[^}]*background/);
});

test('文件、变更、预览、改动和横屏对话标签都使用 fp-tab', () => {
  for (const kind of ['files', 'changes', 'view', 'diff', 'chat']) {
    const html = tabHtml({ id: kind, kind, title: kind }, { active: true });
    assert.match(html, /class="fp-tab active/);
    assert.match(html, /aria-selected="true"/);
  }
});
