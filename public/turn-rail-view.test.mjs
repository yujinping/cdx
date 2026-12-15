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

test('产物分组带 data-turn-id 并保存实际渲染摘要', async () => {
  const js = await read('app.js');
  const block = between(js, 'function paintArtifactView()', 'const scheduleArtifactRefresh');
  assert.match(block, /data-turn-id="\$\{esc\(/);
  assert.match(block, /artifactRailGroups\s*=/);
  assert.match(block, /invalidateRailPositions\(\)/);
  assert.match(block, /scheduleRailRender\(\)/);
});

test('步骤条按当前内容视图选择数据源与滚动容器', async () => {
  const js = await read('app.js');
  const model = between(js, 'function railModel()', 'function scheduleRailRender(');
  assert.match(model, /convoView\.mode === 'artifacts'/);
  assert.match(model, /artifactRailGroups/);
  assert.match(model, /\$\('#artifact-view'\)/);
  assert.match(model, /\.ap-group\[data-turn-id=/);
  assert.match(model, /\$\('#messages'\)/);
  assert.match(model, /turnGroups\(\)/);
});

test('产物视图步骤条只显示有产物的分组且少于两组隐藏', async () => {
  const js = await read('app.js');
  const render = between(js, 'function renderTurnRail()', 'function scheduleRailActive');
  assert.match(render, /railModel\(\)/);
  assert.match(render, /groups\.length < 2/);
  assert.match(render, /model\.kind/);
});

test('点击步骤条滚动当前视图容器', async () => {
  const js = await read('app.js');
  const jump = between(js, 'function jumpToTurn(', 'function initTurnRail()');
  assert.match(jump, /railModel\(\)/);
  assert.match(jump, /model\.scroller/);
  assert.match(jump, /model\.node\(/);
  assert.match(jump, /box\.scrollTo\(/);
  assert.match(jump, /model\.kind !== 'chat'/);
});

test('滚动激活与尺寸变化同时覆盖会话区和产物区', async () => {
  const js = await read('app.js');
  const init = between(js, 'function initTurnRail()', 'function renderBanner()');
  assert.match(init, /#artifact-view/);
  assert.match(init, /addEventListener\('scroll', scheduleRailActive/);
  assert.match(init, /ro\.observe\(artBox\)/);
});

test('切换会话/产物视图立即重绘步骤条并收起预览', async () => {
  const js = await read('app.js');
  const apply = between(js, 'function applyConvoView()', 'function setConvoView');
  assert.match(apply, /invalidateRailPositions\(\)/);
  assert.match(apply, /hideRailPreview\(\)/);
  assert.match(apply, /scheduleRailRender\(\)/);
});

test('产物视图预览列出该回合产物文件名', async () => {
  const js = await read('app.js');
  const model = between(js, 'function railModel()', 'function scheduleRailRender(');
  assert.match(model, /names/);
  assert.match(model, /railArtifactText/);
  assert.match(js, /等 \$\{names\.length\} 个文件/);
  const preview = between(js, 'function showRailPreview(', 'let jumpSeq');
  assert.match(preview, /railModel\(\)/);
  assert.match(preview, /g\.heading/);
});
