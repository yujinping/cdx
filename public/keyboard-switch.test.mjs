import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('Cmd/Ctrl+K 打开快速切换浮层，而不是左栏搜索', async () => {
  const html = await read('index.html');
  assert.match(html, /id="quick-switch"/);
  assert.match(html, /id="quick-switch-input"/);
  assert.match(html, /id="quick-switch-list"/);
  const js = await read('app.js');
  assert.match(js, /function openQuickSwitch\(/);
  assert.match(js, /function paintQuickSwitch\(/);
  assert.match(js, /state\.threads/);
  assert.match(js, /threadLabel\(t\)/);
  assert.match(js, /quickSwitchState/);
  const at = js.indexOf("e.key.toLowerCase() === 'k'");
  assert.ok(at > 0);
  const segment = js.slice(at - 180, at + 220);
  assert.doesNotMatch(segment, /openSearch\(true\)/);
  assert.match(segment, /openQuickSwitch\(\)/);
});

test('Alt+上下按侧栏可见顺序切会话并遵守输入/收起边界', async () => {
  const js = await read('app.js');
  assert.match(js, /neighborSession\(/);
  assert.match(js, /treeFlatten\(wsTree\)/);
  const at = js.indexOf("e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')");
  assert.ok(at > 0);
  const around = js.slice(Math.max(0, at - 120), at + 520);
  assert.match(around, /ArrowUp/);
  assert.match(around, /ArrowDown/);
  assert.match(around, /isEditableTarget/);
  assert.match(around, /side-collapsed/);
  const { neighborSession } = await import('./shortcuts.js');
  assert.equal(neighborSession(['a', 'b'], 'a', -1), null);
});
