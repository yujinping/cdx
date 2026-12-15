import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function rootSelectionRule(css) {
  const match = css.match(/(?:^|\n)(\.fp-head,\s*\.fp-head \*)\s*\{([^}]*)\}/);
  assert.ok(match, '缺少文件页当前工作区根行及其子节点的文本选择规则');
  return { selector: match[1], body: match[2] };
}

test('文件页当前工作区根行及其子节点禁止文本选择', async () => {
  const css = await read('style.css');
  const rule = rootSelectionRule(css);
  const selector = rule.selector.replace(/\s+/g, ' ').replace(/\s*,\s*/g, ', ').trim();

  assert.equal(selector, '.fp-head, .fp-head *');
  assert.match(rule.body, /-webkit-user-select:\s*none/);
  assert.match(rule.body, /(?:^|;)\s*user-select:\s*none/);
});

test('禁止选择不改变当前工作区根行的复制与菜单入口', async () => {
  const js = await read('app.js');
  const start = js.indexOf('  const head =');
  const end = js.indexOf("  $('#btn-collapse')", start);
  assert.ok(start >= 0 && end > start, '缺少文件页当前工作区根行事件块');
  const block = js.slice(start, end);

  assert.match(block, /head\?\.addEventListener\('click', copyCwd\)/);
  assert.match(block, /head\?\.addEventListener\('contextmenu',[\s\S]*?dirMenuItems\(root\)/);
  assert.match(block, /e\.key === 'ContextMenu' \|\| \(e\.shiftKey && e\.key === 'F10'\)/);
  assert.match(block, /e\.key !== 'Enter' && e\.key !== ' '/);
});
