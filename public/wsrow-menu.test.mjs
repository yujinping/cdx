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
  const at = js.indexOf('function wsMenuItems(dir, removable = true)');
  assert.ok(at >= 0, '缺少 wsMenuItems');
  const block = js.slice(at, at + 400);
  assert.match(block, /dirMenuItems\(dir, true\)/);
  assert.match(block, /\{ sep: true \}/);
  assert.match(block, /label: '从列表移除'/);
  assert.match(block, /danger: true/);
  assert.match(block, /removeWorkspace\(dir\)/);
});

test('不可移除的节点（合成目录）菜单不含「从列表移除」', async () => {
  const js = await read('app.js');
  const at = js.indexOf('function wsMenuItems(dir, removable = true)');
  assert.ok(at >= 0, '缺少 wsMenuItems');
  const block = js.slice(at, at + 400);
  assert.match(block, /if \(!removable\) return items;/);
  assert.ok(
    block.indexOf('if (!removable) return items;') < block.indexOf("label: '从列表移除'"),
    '不可移除分支必须在构造移除项之前返回',
  );
});

test('工作区树节点不加左侧高亮边', async () => {
  const [js, css] = await Promise.all([read('app.js'), read('style.css')]);
  assert.doesNotMatch(css, /\.ws-row\.branch-active/);
  assert.doesNotMatch(js, /branch-active/);
});

test('合成树节点用文件夹图标区分，真实工作区行不加图标', async () => {
  const [js, css] = await Promise.all([read('app.js'), read('style.css')]);
  const at = js.indexOf('function wsNodeHtml(');
  assert.ok(at >= 0);
  const block = js.slice(at, js.indexOf('function setCwd(', at));
  assert.match(block, /const folder = node\.synthetic/);
  assert.match(block, /<span class="ws-folder" aria-hidden="true">\$\{folderIcon\(expanded\)\}<\/span>/);
  assert.match(block, /\$\{folder\}/);
  assert.match(css, /\.ws-folder\s*\{[^}]*width:\s*12px;[^}]*height:\s*12px;[^}]*color:\s*var\(--folder-ink\);/);
  assert.match(css, /\.ws-folder svg\s*\{[^}]*width:\s*12px;[^}]*height:\s*12px;/);
  assert.ok(js.includes("String(p).replace(/\\\\/g, '/')"), 'baseName 应兼容 Windows 反斜杠');
});

test('右栏当前工作区文件头显示打开的文件夹图标', async () => {
  const [html, js, css] = await Promise.all([read('index.html'), read('app.js'), read('style.css')]);
  assert.match(html, /<span class="fp-folder" id="fp-folder" aria-hidden="true"><\/span>\s*<span class="fp-title" id="fp-root">/);
  assert.match(js, /function fpSyncChrome\(\) \{[\s\S]*?\$\('#fp-folder'\)[\s\S]*?\.innerHTML = folderIcon\(true\)/);
  assert.match(css, /\.fp-folder\s*\{[^}]*width:\s*12px;[^}]*height:\s*12px;[^}]*color:\s*var\(--folder-ink\);/);
});

test('点「⋯」按按钮位置打开 wsMenuItems，并阻止冒泡', async () => {
  const js = await read('app.js');
  const at = js.indexOf("act.dataset.act === 'ws-menu'");
  assert.ok(at >= 0, '缺少 ws-menu 点击分支');
  const block = js.slice(at, at + 420);
  assert.match(block, /e\.stopPropagation\(\)/);
  assert.match(block, /getBoundingClientRect\(\)/);
  assert.match(block, /openCtxMenu\(rect\.left, rect\.bottom \+ 4, wsMenuItems\(p, !wsNodeOf\(p\)\?\.synthetic\)\)/);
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

test('会话列表滚动到底自动加载，不再显示「加载更多」按钮', async () => {
  const [js, html, css] = await Promise.all([read('app.js'), read('index.html'), read('style.css')]);
  assert.doesNotMatch(html, /id="btn-more"/);
  assert.doesNotMatch(js, /btn-more/);
  assert.doesNotMatch(css, /\.more-btn/);
  assert.match(js, /\$\('#ws-tree'\)\.addEventListener\('scroll', maybeLoadMoreThreads/);
  assert.match(js, /import \{[^}]*hasExpandedWorkspace[^}]*\} from '\.\/wstree\.js';/);
  const at = js.indexOf('function paintWorkspaces()');
  assert.ok(at >= 0);
  const block = js.slice(at, js.indexOf('function wsNodeHtml(', at));
  assert.match(block, /maybeLoadMoreThreads\(\);/);
  const moreAt = js.indexOf('function maybeLoadMoreThreads()');
  assert.ok(moreAt >= 0, '缺少 maybeLoadMoreThreads');
  const more = js.slice(moreAt, moreAt + 700);
  assert.match(more, /hasExpandedWorkspace\(wsTree, wsExpanded\)/);
  assert.match(more, /scrollHeight - box\.scrollTop - box\.clientHeight/);
  assert.match(more, /loadThreads\(\)/);
});

test('左栏工作区列表显示纵向滚动条，可拖动', async () => {
  const css = await read('style.css');
  const block = css.match(/\.ws-tree \{([^}]*)\}/)[1];
  assert.match(block, /overflow-y:\s*auto;/);
  assert.match(block, /margin:\s*0 -12px 0 -4px;/, '右侧负边距应抵消侧栏 12px 内边距，滚动条贴右边线');
  assert.doesNotMatch(block, /scrollbar-width:\s*none/);
  assert.doesNotMatch(css, /\.ws-tree::-webkit-scrollbar\s*\{[^}]*display:\s*none/);
});
