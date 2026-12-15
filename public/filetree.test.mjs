import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { treeRows, treeKey } from './filetree.js';

const dir = (name, path) => ({ name, path, type: 'dir' });
const file = (name, path) => ({ name, path, type: 'file' });

const cache = new Map([
  ['/r', [dir('src', '/r/src'), file('a.md', '/r/a.md')]],
  ['/r/src', [file('x.js', '/r/src/x.js'), dir('inner', '/r/src/inner')]],
  ['/r/src/inner', [file('y.js', '/r/src/inner/y.js')]],
]);

const rowsOf = (rows) => rows.map((r) => [r.entry.path, r.depth]);

test('treeRows：只展开根目录时只出现第一层', () => {
  assert.deepEqual(rowsOf(treeRows(cache, '/r', new Set(['/r']))), [
    ['/r/src', 0],
    ['/r/a.md', 0],
  ]);
});

test('treeRows：展开两层按顺序插在父目录后面', () => {
  assert.deepEqual(rowsOf(treeRows(cache, '/r', new Set(['/r', '/r/src']))), [
    ['/r/src', 0],
    ['/r/src/x.js', 1],
    ['/r/src/inner', 1],
    ['/r/a.md', 0],
  ]);
});

test('treeRows：全展开时深度逐层加一', () => {
  const rows = rowsOf(treeRows(cache, '/r', new Set(['/r', '/r/src', '/r/src/inner'])));
  assert.deepEqual(rows, [
    ['/r/src', 0],
    ['/r/src/x.js', 1],
    ['/r/src/inner', 1],
    ['/r/src/inner/y.js', 2],
    ['/r/a.md', 0],
  ]);
});

test('treeRows：从子树起画时用传入的起始深度', () => {
  const rows = rowsOf(treeRows(cache, '/r/src', new Set(['/r/src', '/r/src/inner']), 2));
  assert.deepEqual(rows, [
    ['/r/src/x.js', 2],
    ['/r/src/inner', 2],
    ['/r/src/inner/y.js', 3],
  ]);
});

test('treeRows：缓存缺失 / 空缓存返回空', () => {
  assert.deepEqual(treeRows(cache, '/nope'), []);
  assert.deepEqual(treeRows(new Map(), '/r', new Set(['/r'])), []);
});

test('treeKey：同样的行签名相同，路径/类型/深度/顺序变化都不同', () => {
  const base = treeRows(cache, '/r', new Set(['/r', '/r/src']));
  assert.equal(treeKey(base), treeKey(treeRows(cache, '/r', new Set(['/r', '/r/src']))));

  const noNested = treeRows(cache, '/r', new Set(['/r']));
  assert.notEqual(treeKey(base), treeKey(noNested));

  const retyped = base.map((r, i) => (i === 1 ? { ...r, entry: { ...r.entry, type: 'dir' } } : r));
  assert.notEqual(treeKey(base), treeKey(retyped));

  const deeper = base.map((r, i) => (i === 1 ? { ...r, depth: r.depth + 1 } : r));
  assert.notEqual(treeKey(base), treeKey(deeper));

  const swapped = [base[1], base[0], ...base.slice(2)];
  assert.notEqual(treeKey(base), treeKey(swapped));
});

test('treeKey：空行列表是空串', () => {
  assert.equal(treeKey([]), '');
});

test('文件树：打开目录使用独立图标，展开箭头更大', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /function folderIcon\(open = false\)/);
  assert.match(js, /M2\.55912 7\.93683/);
  assert.match(js, /opacity="0\.16"/);
  assert.match(js, /M1\.50439 3\.11059/);
  assert.match(js, /caret\.innerHTML = '<svg/);

  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  const caret = css.match(/\.fp-caret \{([^}]*)\}/);
  assert.ok(caret, '缺少文件树展开箭头样式');
  assert.match(caret[1], /width: 14px/);
  assert.match(caret[1], /top: 1px/);
  assert.match(css, /\.fp-caret svg \{ width: 13px; height: 13px/);
  assert.match(css, /\.fp-spacer \{ width: 14px/);
  assert.match(css, /\.fp-icon-dir \{ color: var\(--folder-ink\); \}/);
  assert.match(css, /\.fp-icon-dir svg \{ display: block; width: 12px; height: 12px; \}/);
  assert.match(css, /\.fp-icon:not\(\.fp-icon-dir\) svg \{/);
});

test('文件夹图标使用 DSH 中性色，亮暗主题均有对比', async () => {
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  const dark = css.match(/:root \{([\s\S]*?)\n\}/);
  const light = css.match(/:root\[data-theme="light"\] \{([\s\S]*?)\n\}/);
  assert.ok(dark && light);
  assert.match(dark[1], /--folder-ink:\s*#adb2b8;/);
  assert.match(light[1], /--folder-ink:\s*#81858c;/);
});

test('文件树：展开 / 收起目录时切换文件夹图标', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  const at = js.indexOf("const open = !fp.expanded.has(p);");
  assert.ok(at >= 0);
  const block = js.slice(at, at + 700);
  assert.match(block, /\.fp-caret'\)\?\.classList\.toggle\('open', open\)/);
  assert.match(block, /querySelector\('\.fp-icon-dir'\)/);
  assert.match(block, /dirIcon\.innerHTML = folderIcon\(open\)/);
});

test('文件树：常见文件类型有独立形状和主题感知配色', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  for (const marker of ['SVG_CODE', 'SVG_TAG', 'SVG_BRACES', 'SVG_HASH', 'SVG_MD', 'SVG_TERMINAL', 'SVG_DB', 'SVG_SHEET', 'SVG_VIDEO', 'SVG_AUDIO', 'SVG_FONT', 'SVG_HEX']) {
    assert.match(js, new RegExp(`const ${marker} =`), `缺少 ${marker} 图标`);
  }
  assert.match(js, /tsx: \['TSX', '#61dafb'\]/);
  assert.match(js, /vue: \['V', '#42b883'\]/);
  assert.match(js, /return `light-dark\(#\$\{ch\(/);

  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  assert.match(css, /:root \{\n  color-scheme: dark;/);
});
