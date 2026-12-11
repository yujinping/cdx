import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL(`./${name}`, import.meta.url), 'utf8');

test('设置里的权限与置顶上限使用定制下拉，而不是原生 select', async () => {
  const html = await read('index.html');
  assert.match(html, /<div id="settings-default-permission" class="settings-select"/);
  assert.match(html, /<div id="settings-pinned-max" class="settings-select/);
  assert.doesNotMatch(html, /<select id="settings-default-permission"/);
  assert.doesNotMatch(html, /<select id="settings-pinned-max"/);
});

test('设置下拉在选项右侧展开，并复用设置面板的描边样式', async () => {
  const css = await read('style.css');
  const row = css.match(/\.settings-row-select \{([^}]*)\}/);
  assert.ok(row, '缺少设置下拉行布局');
  assert.match(row[1], /grid-template-columns: minmax\(0, 1fr\) auto/);
  const trigger = css.match(/\.settings-select \.dd-trigger \{([^}]*)\}/);
  assert.ok(trigger, '缺少设置下拉触发器样式');
  assert.match(trigger[1], /background: var\(--bg\)/);
  assert.match(trigger[1], /border: 1px solid var\(--border\)/);
});

test('亮色主题为 @ 文件补全覆盖浅色菜单', async () => {
  const css = await read('style.css');
  assert.match(css, /--popover: #ffffff/);
  assert.match(css, /:root\[data-theme="light"\] \.file-pop \{ border-color: #dfe4ea/);
  assert.match(css, /:root\[data-theme="light"\] \.file-pop-item\.on, :root\[data-theme="light"\] \.file-pop-item:hover/);
});

test('常规设置的选项独立滚动，完成按钮固定在滚动区外', async () => {
  const html = await read('index.html');
  assert.match(html, /<div id="pane-general"[^>]*>\s*<div class="settings-scroll">/);
  assert.match(html, /<\/div>\s*<div class="dialog-actions">\s*<span class="cost-spacer"><\/span>\s*<button id="settings-done"/);

  const css = await read('style.css');
  const pane = css.match(/\.settings-pane \{([^}]*)\}/);
  assert.ok(pane, '缺少设置面板样式');
  assert.match(pane[1], /overflow: hidden/);
  const scroll = css.match(/\.settings-scroll \{([^}]*)\}/);
  assert.ok(scroll, '缺少设置滚动区样式');
  assert.match(scroll[1], /overflow-y: auto/);
});

test('设置弹窗使用轻遮罩，不模糊背景', async () => {
  const css = await read('style.css');
  const modal = css.match(/#settings\.modal \{([^}]*)\}/);
  assert.ok(modal, '缺少设置弹窗遮罩样式');
  assert.match(modal[1], /background: rgba\(0, 0, 0, 0\.28\)/);
  assert.match(modal[1], /backdrop-filter: none/);
  assert.doesNotMatch(modal[1], /blur\(/);
});

