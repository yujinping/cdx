import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

test('启动进度条使用 transform 动画，避免逐帧触发布局', async () => {
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  const bar = [...css.matchAll(/\.boot-bar i \{([^}]*)\}/g)].find((m) => /width: 40%/.test(m[1]));
  assert.ok(bar, '缺少启动进度条样式');
  assert.match(bar[1], /will-change: transform/);
  assert.match(css, /@keyframes bootSlide \{\s*0% \{ transform: translateX\(-100%\); \}/);
});

test('系统要求减弱动态效果时，启动进度条仍保持滑动', async () => {
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  assert.match(css, /\*,\s*\*::before,\s*\*::after \{[^}]*animation: none !important;/);
  assert.match(css, /\.boot-bar i \{\s*animation: bootSlide 1\.2s[^;]*!important;/);
});

