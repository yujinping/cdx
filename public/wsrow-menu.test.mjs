import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('工作区行「⋯」按钮常驻模板且在所有端可用，带完整无障碍属性', async () => {
  const js = await read('app.js');
  const tag = (js.match(/<button class="mini ws-menu-btn"[^>]*>⋯<\/button>/) || [''])[0];
  assert.ok(tag, 'wsNodeHtml 缺少 ws-menu 按钮');
  assert.match(tag, /data-act="ws-menu"/);
  assert.match(tag, /data-path="\$\{esc\(node\.path\)\}"/);
  assert.match(tag, /title="工作区操作"/);
  assert.match(tag, /aria-label="工作区操作"/);
  assert.match(tag, /aria-haspopup="menu"/);
  assert.match(tag, /aria-expanded="false"/);
});

test('行内按钮是「⋯」在前、「＋」在后，没有裸的「✕ 从列表移除」', async () => {
  const js = await read('app.js');
  const menu = js.indexOf('data-act="ws-menu"');
  const add = js.indexOf('data-act="new-in"');
  assert.ok(menu >= 0 && add > menu, '「⋯」应在「＋」之前');
  const actsAt = js.indexOf('<span class="ws-acts">');
  const acts = js.slice(actsAt, js.indexOf('</div>', actsAt));
  assert.ok(actsAt >= 0, '缺少 ws-acts 模板');
  assert.doesNotMatch(js, /data-act="hide"/);
  assert.doesNotMatch(acts, />✕<\/button>/);
  assert.doesNotMatch(js, /data-act="hide"\)\s*\{/);
});

test('「⋯」菜单 = dirMenuItems 全部项 + 分隔线 + 危险样式的从列表移除', async () => {
  const js = await read('app.js');
  const at = js.indexOf('function wsMenuItems(dir)');
  assert.ok(at >= 0, '缺少 wsMenuItems');
  const block = js.slice(at, at + 400);
  assert.match(block, /dirMenuItems\(dir, true\)/);
  assert.match(block, /\{ sep: true \}/);
  assert.match(block, /label: '从列表移除'/);
  assert.match(block, /danger: true/);
  assert.match(block, /removeWorkspace\(dir\)/);
});

test('点「⋯」按按钮位置打开 wsMenuItems，并阻止冒泡', async () => {
  const js = await read('app.js');
  const at = js.indexOf("act.dataset.act === 'ws-menu'");
  assert.ok(at >= 0, '缺少 ws-menu 点击分支');
  const block = js.slice(at, at + 420);
  assert.match(block, /e\.stopPropagation\(\)/);
  assert.match(block, /getBoundingClientRect\(\)/);
  assert.match(block, /openCtxMenu\(rect\.left, rect\.bottom \+ 4, wsMenuItems\(p\)\)/);
  assert.match(block, /setAttribute\('aria-expanded', 'true'\)/);
});

test('关闭菜单时复位「⋯」的 aria-expanded', async () => {
  const js = await read('app.js');
  const at = js.indexOf('function hideCtxMenu()');
  assert.ok(at >= 0);
  const block = js.slice(at, at + 320);
  assert.match(block, /\.ws-menu-btn\[aria-expanded="true"\]/);
});

test('「⋯」不再只在触屏常驻：桌面悬停显示、触屏 / 窄屏常驻', async () => {
  const css = await read('style.css');
  assert.doesNotMatch(css, /\.ws-menu-btn\s*\{\s*display:\s*none;\s*\}/);
  const blocks = [...css.matchAll(/@media \(max-width: 820px\), \(pointer: coarse\) \{([\s\S]*?)\n\}/g)]
    .map((m) => m[1]);
  const block = blocks.find((b) => b.includes('.ws-acts'));
  assert.ok(block, '缺少工作区操作区的触屏 / 窄屏媒体查询');
  assert.match(block, /\.ws-acts\s*\{\s*display:\s*flex;\s*\}/);
  assert.match(block, /\.ws-meta\s*\{\s*display:\s*none;\s*\}/);
});

test('工作区行右键取消自定义菜单，只阻止原生菜单', async () => {
  const js = await read('app.js');
  const at = js.indexOf("tree.addEventListener('contextmenu'");
  assert.ok(at >= 0);
  const block = js.slice(at, at + 160);
  assert.match(block, /e\.preventDefault\(\)/);
  assert.doesNotMatch(block, /openCtxMenu/);
  assert.doesNotMatch(js, /openCtxMenuAtEvent\(e, row, dirMenuItems/);
});
