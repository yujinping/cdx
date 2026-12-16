import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function ruleBody(css, selector) {
  const start = css.indexOf(selector);
  assert.ok(start >= 0, `缺少规则：${selector}`);
  const open = css.indexOf('{', start);
  const close = css.indexOf('}', open);
  return css.slice(open + 1, close);
}

test('桌面普通右栏贴着 Grid 内容区底部，顶部仍从顶栏第二行开始', async () => {
  const css = await read('style.css');
  const selector = 'html:not([data-layout="phone-landscape"]) body.fp-open:not(.fp-full) .filepanel';
  const body = ruleBody(css, selector);

  assert.match(body, /align-self:\s*stretch/);
  assert.match(body, /margin-top:\s*calc\(var\(--topbar-h\) - var\(--convo-tabs-h\)\)/);
  assert.match(body, /height:\s*auto/);
  assert.match(body, /min-height:\s*0/);
  assert.doesNotMatch(body, /(?:^|;)\s*height:\s*[^;]*100dvh/);
  assert.doesNotMatch(body, /(?:^|;)\s*overflow(?:-y)?:\s*hidden/);
  assert.match(body, /top:\s*auto/);
  assert.match(body, /right:\s*auto/);
  assert.match(body, /bottom:\s*auto/);
});

test('全屏右栏与手机横屏保持各自的高度模型', async () => {
  const css = await read('style.css');
  const full = ruleBody(css, 'body.fp-full.fp-open .filepanel');
  const landscape = ruleBody(css, 'html[data-layout="phone-landscape"] #filepanel');

  assert.match(full, /position:\s*fixed[^}]*inset:\s*0/);
  assert.match(landscape, /position:\s*relative/);
  assert.match(landscape, /grid-row:\s*2/);
});

test('根元素继续只禁止横向溢出，不用全局隐藏掩盖超出的面板', async () => {
  const css = await read('style.css');
  const root = ruleBody(css, 'html, body');

  assert.match(root, /overflow-x:\s*hidden/);
  assert.doesNotMatch(root, /(?:^|;)\s*overflow:\s*hidden/);
});

test('standalone 顶部让位与全屏安全区规则不被本次布局修改影响', async () => {
  const css = await read('style.css');

  assert.match(css, /@media \(display-mode:\s*standalone\)\s*\{[\s\S]*?#app\s*\{[^}]*padding-top:\s*calc\(env\(safe-area-inset-top\) \+ 12px\)/);
  assert.match(css, /@media \(display-mode:\s*standalone\)\s*\{[\s\S]*?body\.fp-full\.fp-open \.filepanel\s*\{[^}]*padding-top:\s*calc\(env\(safe-area-inset-top\) \+ 12px\)/);
});

test('右栏 pane 裁切自己的内容，不外溢到工具栏', async () => {
  const css = await read('style.css');
  const pane = ruleBody(css, '.fp-pane {');

  assert.match(pane, /overflow:\s*hidden/);
});

test('右栏标签栏及其内容禁止选中文本', async () => {
  const css = await read('style.css');
  const block = css.match(/\.fp-tabs,\s*\.fp-tabs \*\s*\{([^}]*)\}/);

  assert.ok(block, '缺少 .fp-tabs 禁止选择的规则');
  assert.match(block[1], /-webkit-user-select:\s*none/);
  assert.match(block[1], /(?:^|;)\s*user-select:\s*none/);
});

