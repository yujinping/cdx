import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function rule(css, selector) {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const m = css.match(new RegExp('(?:^|\\n)' + escaped + '\\s*\\{([^}]*)\\}'));
  assert.ok(m, `缺少 ${selector} 规则`);
  return m[1];
}

test('变更数字徽标去掉背景，暗色与亮色主题都不带底色', async () => {
  const css = await read('style.css');
  const block = rule(css, '.fp-count');
  assert.doesNotMatch(block, /background/);
  assert.doesNotMatch(css, /data-theme="light"\]\s+\.fp-count\s*\{[^}]*background/);
});

test('变更数字保留原有排版与选中态颜色', async () => {
  const css = await read('style.css');
  const block = rule(css, '.fp-count');
  assert.match(block, /min-width:\s*16px/);
  assert.match(block, /font-variant-numeric:\s*tabular-nums/);
  assert.match(rule(css, '.fp-tab.active .fp-count'), /color:\s*var\(--text\)/);
  assert.match(rule(css, '.fp-count[hidden]'), /display:\s*none/);
});
