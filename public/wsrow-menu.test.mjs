import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('工作区行生成常驻「⋯」按钮，带完整无障碍属性', async () => {
  const js = await read('app.js');
  const tag = (js.match(/<button class="mini ws-menu-btn"[^>]*>⋯<\/button>/) || [''])[0];
  assert.ok(tag, 'paintWorkspaces 缺少 ws-menu 按钮');
  assert.match(tag, /data-act="ws-menu"/);
  assert.match(tag, /data-path="\$\{esc\(g\.path\)\}"/);
  assert.match(tag, /title="工作区操作"/);
  assert.match(tag, /aria-label="工作区操作"/);
  assert.match(tag, /aria-haspopup="menu"/);
  assert.match(tag, /aria-expanded="false"/);
});

test('点「⋯」按按钮位置打开同一份 dirMenuItems 菜单，并阻止冒泡', async () => {
  const js = await read('app.js');
  const at = js.indexOf("act.dataset.act === 'ws-menu'");
  assert.ok(at >= 0, '缺少 ws-menu 点击分支');
  const block = js.slice(at, at + 420);
  assert.match(block, /e\.stopPropagation\(\)/);
  assert.match(block, /getBoundingClientRect\(\)/);
  assert.match(block, /openCtxMenu\(rect\.left, rect\.bottom \+ 4, dirMenuItems\(p, true\)\)/);
  assert.match(block, /setAttribute\('aria-expanded', 'true'\)/);
});

test('关闭菜单时复位「⋯」的 aria-expanded', async () => {
  const js = await read('app.js');
  const at = js.indexOf('function hideCtxMenu()');
  assert.ok(at >= 0);
  const block = js.slice(at, at + 320);
  assert.match(block, /\.ws-menu-btn\[aria-expanded="true"\]/);
});

test('桌面隐藏「⋯」，触屏 / 窄屏常驻工作区操作区', async () => {
  const css = await read('style.css');
  assert.match(css, /\.ws-menu-btn\s*\{\s*display:\s*none;\s*\}/);
  const blocks = [...css.matchAll(/@media \(max-width: 820px\), \(pointer: coarse\) \{([\s\S]*?)\n\}/g)]
    .map((m) => m[1]);
  const block = blocks.find((b) => b.includes('ws-menu-btn'));
  assert.ok(block, '缺少工作区操作区的触屏 / 窄屏媒体查询');
  assert.match(block, /\.ws-menu-btn\s*\{\s*display:\s*inline-flex/);
  assert.match(block, /\.ws-acts\s*\{\s*display:\s*flex;\s*\}/);
  assert.match(block, /\.ws-meta\s*\{\s*display:\s*none;\s*\}/);
});

test('桌面右键菜单行为保留（同一 dirMenuItems）', async () => {
  const js = await read('app.js');
  assert.match(js, /openCtxMenu\(e\.clientX, e\.clientY, dirMenuItems\(row\.dataset\.path, true\)\)/);
});
