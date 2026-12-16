import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL(`./${name}`, import.meta.url), 'utf8');

test('设置里的权限与置顶上限使用定制下拉，而不是原生 select', async () => {
  const html = await read('index.html');
  assert.match(html, /<div id="settings-default-permission" class="settings-select"/);
  assert.match(html, /<div id="settings-pinned-max" class="settings-select/);
  assert.match(html, /<div id="settings-read-limit" class="settings-select/);
  assert.doesNotMatch(html, /<select id="settings-default-permission"/);
  assert.doesNotMatch(html, /<select id="settings-pinned-max"/);
  assert.doesNotMatch(html, /<select id="settings-read-limit"/);
  assert.match(html, /已读条数/);
  assert.match(html, /0 不显示已读分组/);
});

test('已读条数设置读取 0–9 选项并默认 3', async () => {
  const js = await read('app.js');
  const av = await read('attentionview.js');
  assert.match(js, /settings-read-limit/);
  assert.match(js, /attentionReadLimitOf/);
  assert.match(av, /READ_LIMIT_OPTIONS = \[0, 1, 2, 3, 4, 5, 6, 7, 8, 9\]/);
  assert.match(av, /DEFAULT_READ_LIMIT = 3/);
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


test('设置里没有「显示花费指标」，输入框下方也没有花费胶囊', async () => {
  const html = await read('index.html');
  assert.doesNotMatch(html, /id="settings-money"/);
  assert.doesNotMatch(html, /显示花费指标/);
  assert.doesNotMatch(html, /id="stat-cost"/);
  assert.doesNotMatch(html, /id="stat-total"/);
});

test('花费统计与 /cost 命令的代码已删除，优化 Tab 保留', async () => {
  const js = await read('app.js');
  for (const sym of ['paintCost', 'moneyVisible', 'renderCostStats', 'costOfUsage', 'costForThread', 'fmtMoney', "cmd === '/cost'", "insert: '/cost "]) {
    assert.ok(!js.includes(sym), `app.js 仍残留 ${sym}`);
  }
  assert.match(js, /function renderCostPanel\(/);
  assert.match(js, /<h3>配置体检<\/h3>/);
  assert.match(js, /<h3>价格与写入<\/h3>/);
  assert.doesNotMatch(js, /<h3>当前会话<\/h3>/);
  const css = await read('style.css');
  assert.doesNotMatch(css, /\.cost-cny/);
  assert.doesNotMatch(css, /\.cost-stats/);
});
