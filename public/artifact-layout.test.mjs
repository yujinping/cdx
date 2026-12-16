import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function between(source, start, end) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `缺少 ${start}`);
  const tail = source.indexOf(end, at + start.length);
  assert.ok(tail > at, `缺少 ${end}`);
  return source.slice(at, tail);
}

test('产物页移除路径与分类小标题，每回合改用 ap-grid 卡片流', async () => {
  const js = await read('app.js');
  assert.doesNotMatch(js, /class="ap-copy"|class="ap-row-rel"|class="ap-sub"|artifactGlyph\(/);
  assert.match(js, /function artifactCardHtml\(/);
  const block = between(js, 'function paintArtifactView()', 'const scheduleArtifactRefresh');
  assert.match(block, /class="ap-grid"/);
  assert.match(block, /map\(artifactCardHtml\)/);
  assert.doesNotMatch(block, /buckets|subs\s*=/);
});

test('产物卡片与文件树共用同一套 fileSpec 图标', async () => {
  const js = await read('app.js');
  assert.match(js, /function fileIconParts\(/);
  const treeRow = between(js, 'function fpRow(', 'function fpRenderAll');
  assert.match(treeRow, /fileIconParts\(entry\.name\)/);
  const card = between(js, 'function artifactCardHtml(', 'function artifactTotal');
  assert.match(card, /fileIconParts\(name\)/);
  assert.match(card, /class="fp-icon ap-icon"/);
});

test('产物点击在右栏打开，右键与移动菜单复用文件树菜单', async () => {
  const js = await read('app.js');
  const bind = between(js, 'function bindArtifactView()', 'const SVG_OPEN_OTHER');
  assert.match(bind, /closest\('\.ap-menu-btn'\)/);
  assert.match(bind, /fileMenuItems\(card\.dataset\.path\)/);
  assert.match(bind, /openArtifact\(card\.dataset\.path\)/);
  assert.match(bind, /closest\('\.ap-card'\)/);
  assert.match(js, /\.ap-menu-btn\[aria-expanded="true"\]/);
});

test('产物卡片提供移动端菜单按钮并使用无障碍属性', async () => {
  const js = await read('app.js');
  const card = between(js, 'function artifactCardHtml(', 'function artifactTotal');
  assert.match(card, /class="ap-menu-btn mini"/);
  assert.match(card, /aria-haspopup="menu"/);
  assert.match(card, /aria-expanded="false"/);
  assert.match(card, /aria-label=/);
});

test('产物区域禁止文本选择', async () => {
  const css = await read('style.css');
  const block = between(css, '.artifact-view {', '.artifact-view[hidden]');
  assert.match(block, /-webkit-user-select:\s*none/);
  assert.match(block, /user-select:\s*none/);
  const descendants = between(css, '.artifact-view * {', '}');
  assert.match(descendants, /-webkit-user-select:\s*none/);
  assert.match(descendants, /user-select:\s*none/);
});

test('产物网格不限制列数，按 200px 最小卡片宽度自然换行', async () => {
  const css = await read('style.css');
  const block = between(css, '.ap-grid {', '}');
  assert.match(block, /display:\s*grid/);
  assert.match(block, /grid-template-columns:\s*repeat\(auto-fill,\s*minmax\(min\(100%,\s*200px\),\s*1fr\)\)/);
  assert.match(block, /gap:\s*8px/);
  assert.doesNotMatch(block, /repeat\(\s*3\s*,/);
});

test('产物菜单按钮在各输入方式下常显，拆分打开控件不挤掉它', async () => {
  const css = await read('style.css');
  const base = between(css, '.ap-menu-btn {', '}');
  assert.match(base, /display:\s*inline-flex/);
  assert.match(base, /flex:\s*none/);
});
