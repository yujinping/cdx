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

test('会话与产物共享内容列拓宽到 1040px', async () => {
  const css = await read('style.css');
  assert.match(rule(css, ':root'), /--content-max:\s*1040px/);
  for (const selector of [
    '.item', '.history-more', '.av-body', '#composer', '.hint', '.queue',
    '.branch-bar', '.artifact-view > .ap-group', '.ap-hint',
  ]) {
    assert.match(rule(css, selector), /max-width:\s*var\(--content-max\)/, `${selector} 未使用共享内容列`);
  }
  assert.doesNotMatch(css, /^\s*max-width:\s*(?:900|940)px;/m);
});

test('会话区用单格 Grid 让滚动容器铺满，步骤条覆盖在右侧', async () => {
  const css = await read('style.css');
  const convo = rule(css, '#convo');
  assert.match(convo, /display:\s*grid/);
  assert.match(convo, /grid-template:/);
  assert.match(rule(css, '.convo-main'), /grid-area:\s*1 \/ 1/);
  const rail = rule(css, '.turn-rail');
  assert.match(rail, /grid-area:\s*1 \/ 1/);
  assert.match(rail, /justify-self:\s*end/);
});

test('主滚动容器左右对称避让步骤条，窄屏恢复 20px 留白', async () => {
  const css = await read('style.css');
  assert.match(rule(css, '#messages'), /padding:\s*22px calc\(20px \+ var\(--turn-rail-w\)\) 8px/);
  assert.match(rule(css, '.artifact-view'), /padding:\s*18px calc\(20px \+ var\(--turn-rail-w\)\) 24px/);
  assert.match(rule(css, '.agent-view'), /padding:\s*0 calc\(20px \+ var\(--turn-rail-w\)\) 20px/);
  const narrow = [...css.matchAll(/@media \(min-width: 821px\) and \(max-width: 900px\) \{([\s\S]*?)\n\}/g)]
    .map((m) => m[1]).find((block) => block.includes('#messages'));
  assert.ok(narrow, '缺少 821–900px 步骤条隐藏时的留白规则');
  assert.match(narrow, /#messages,\s*\.agent-view,\s*\.artifact-view/);
  assert.match(narrow, /padding-left:\s*20px/);
  assert.match(narrow, /padding-right:\s*20px/);
});

test('步骤条交互区向左避让最右侧滚动条', async () => {
  const css = await read('style.css');
  assert.match(rule(css, '.turn-rail'), /padding-right:\s*12px/);
  const track = rule(css, '.rail-track');
  assert.match(track, /padding:\s*4px 0/);
  assert.match(track, /pointer-events:\s*auto/);
});
