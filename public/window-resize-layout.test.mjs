import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

// 截取 app.js 里某个顶层函数的完整源码。
function jsFunction(src, name) {
  const start = src.indexOf(`function ${name}(`);
  assert.ok(start >= 0, `缺少 function ${name}`);
  const open = src.indexOf('{', start);
  let depth = 0;
  for (let i = open; i < src.length; i++) {
    if (src[i] === '{') depth++;
    else if (src[i] === '}' && --depth === 0) return src.slice(start, i + 1);
  }
  assert.fail(`function ${name} 没有结尾`);
}

test('#app 不再用 --kb-inset 的 calc 高度，高度回到 100dvh', async () => {
  const css = await read('style.css');
  assert.doesNotMatch(css, /--kb-inset/);
  assert.doesNotMatch(css, /calc\(100dvh\s*-\s*var\(--kb-inset/);
  const app = css.match(/(?:^|\n)#app\s*\{([^}]*)\}/);
  assert.ok(app, '#app 规则缺失');
  assert.match(app[1], /height:\s*100dvh;/);
});

test('软键盘补偿只在触摸设备启用，且直接写 #app 内联高度', async () => {
  const js = await read('app.js');
  const fn = jsFunction(js, 'initVisualViewport');
  assert.match(fn, /matchMedia\('\(pointer:\s*coarse\)'\)\.matches/);
  assert.match(fn, /document\.getElementById\('app'\)|querySelector\('#app'\)/);
  assert.match(fn, /\.style\.height\s*=/);
  assert.doesNotMatch(js, /--kb-inset/);
});

test('窗口缩放后延迟复算软键盘余量，避免瞬时错位挂住', async () => {
  const js = await read('app.js');
  const fn = jsFunction(js, 'initVisualViewport');
  assert.match(fn, /window\.addEventListener\('resize'/);
  assert.match(fn, /setTimeout\(/);
});

test('桌面窗口缩放后在下一个任务里刷新根样式，逼 WebKit 重算视口单位', async () => {
  const js = await read('app.js');
  const fn = jsFunction(js, 'initViewportUnitRefresh');
  assert.match(fn, /matchMedia\('\(pointer:\s*coarse\)'\)\.matches/);
  assert.match(fn, /window\.addEventListener\('resize'/);
  assert.match(fn, /setTimeout\(/);
  assert.match(fn, /style\.setProperty\('--viewport-refresh'/);
  assert.match(js, /\ninitViewportUnitRefresh\(\);/);
});

test('右栏并排只在 1100px 以上，窄窗口改覆盖层', async () => {
  const css = await read('style.css');
  const block = css.match(/@media \(min-width: 1100px\) \{([\s\S]*?)\n\}/);
  assert.ok(block, '缺少 @media (min-width: 1100px) 块');
  assert.match(block[1], /body\.fp-open #app \{ grid-template-columns: var\(--side-w, 288px\) minmax\(0, 1fr\) var\(--fp-w, 300px\)/);
  assert.match(block[1], /body\.side-collapsed\.fp-open #app/);
  assert.match(block[1], /body\.fp-open:not\(\.fp-full\) \.filepanel \{[^}]*position:\s*relative/);
  assert.doesNotMatch(css, /@media \(min-width: 821px\) \{\s*body\.fp-open #app/);
});

test('三栏并排时给会话区留 480px（与 CSS 1100 断点一致）', async () => {
  const js = await read('app.js');
  assert.match(js, /GRID_MIN_W\s*=\s*1100/);
  assert.match(js, /MAIN_MIN_W\s*=\s*480/);
  const fn = jsFunction(js, 'widthCap');
  assert.match(fn, /GRID_MIN_W/);
  assert.match(fn, /MAIN_MIN_W/);
});

test('桌面窗口设置最小尺寸，避免拖到不可用', async () => {
  const main = await readFile(new URL('../desktop/main.go', import.meta.url), 'utf8');
  assert.match(main, /MinWidth:\s*640/);
  assert.match(main, /MinHeight:\s*480/);
});
