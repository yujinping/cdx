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

test('CodeMirror 滚动条与交角使用随主题变化的编辑器底色', async () => {
  const css = await read('style.css');

  assert.match(css, /--cm-bg:\s*var\(--code-bg\)/);
  assert.match(css, /:root\[data-theme="light"\]\s*\{[\s\S]*?--cm-bg:\s*#fbfcfd/);

  const start = css.indexOf('.cm-host .CodeMirror-vscrollbar,');
  assert.ok(start >= 0);
  const open = css.indexOf('{', start);
  const close = css.indexOf('}', open);
  const selectors = css.slice(start, open);
  const chrome = css.slice(open + 1, close);
  assert.match(selectors, /\.cm-host \.CodeMirror-hscrollbar/);
  assert.match(selectors, /\.cm-host \.CodeMirror-scrollbar-filler/);
  assert.match(selectors, /\.cm-host \.CodeMirror-gutter-filler/);
  assert.match(chrome, /background:\s*var\(--cm-bg\)/);

  const vtrack = ruleBody(css, '.cm-host .CodeMirror-vscrollbar::-webkit-scrollbar-track');
  assert.match(vtrack, /background:\s*var\(--cm-bg\)/);
  const htrack = ruleBody(css, '.cm-host .CodeMirror-hscrollbar::-webkit-scrollbar-track');
  assert.match(htrack, /background:\s*var\(--cm-bg\)/);
});

test('全局滚动条继续使用透明轨道，修复只作用于 CodeMirror', async () => {
  const css = await read('style.css');
  assert.match(ruleBody(css, '::-webkit-scrollbar-track'), /background:\s*transparent/);
});

test('vendor CodeMirror 样式保持原样，覆盖只来自 style.css', async () => {
  const vendor = await read('vendor/codemirror/codemirror.css');
  assert.match(vendor, /\.CodeMirror-scrollbar-filler,\s*\.CodeMirror-gutter-filler\s*\{\s*background-color:\s*white/);
});
