import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { rowCenterCss, localRowCenterCss } from './topbar.js';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('标题行中心取整像素：桌面有副标题（12 + 35/2 → 30）', () => {
  assert.equal(rowCenterCss({ top: 12, height: 35 }), '30px');
});

test('标题行中心取整像素：桌面无副标题（12 + 22/2）', () => {
  assert.equal(rowCenterCss({ top: 12, height: 22 }), '23px');
});

test('标题行中心取整像素：手机（14 + 22/2）', () => {
  assert.equal(rowCenterCss({ top: 14, height: 22 }), '25px');
});

test('取整到 1px：固定图标不会被放到半像素上', () => {
  assert.equal(rowCenterCss({ top: 13.6, height: 35 }), '31px');
  assert.equal(rowCenterCss({ top: 14.6, height: 35 }), '32px');
  assert.equal(rowCenterCss({ top: 13.25, height: 35 }), '31px');
});

test('顶栏未布局（高度 0 / 没有 rect）返回 null，调用方跳过写入', () => {
  assert.equal(rowCenterCss({ top: 0, height: 0 }), null);
  assert.equal(rowCenterCss(undefined), null);
  assert.equal(rowCenterCss(null), null);
});

test('容器内行中心：顶栏在任何顶部偏移下都得到行内相对中心', () => {
  assert.equal(localRowCenterCss({ top: 109, height: 22 }, { top: 97 }), '23px');
  assert.equal(localRowCenterCss({ top: 22, height: 30 }, { top: 12 }), '25px');
  assert.equal(localRowCenterCss(null, { top: 0 }), null);
  assert.equal(localRowCenterCss({ top: 10, height: 22 }, null), null);
});

test('左栏品牌行与右侧固定按钮共用顶栏第一行中心', async () => {
  const [css, js] = await Promise.all([read('style.css'), read('app.js')]);
  assert.match(css, /--topbar-row1-local: 23px;/);
  const sidebarBlocks = [...css.matchAll(/#sidebar \{([^}]*)\}/g)].map((m) => m[1]);
  assert.match(sidebarBlocks[0], /padding:\s*calc\(var\(--topbar-row1-local(?:,\s*23px)?\) - 15px\) 12px 10px;/);
  const fixedPads = sidebarBlocks.filter((b) => /padding-top:\s*calc\(var\(--topbar-row1-center\) - 15px\);/.test(b));
  assert.equal(fixedPads.length, 2, '手机与横屏抽屉（fixed）应按窗口坐标中心对齐');
  assert.match(js, /localRowCenterCss\(/);
  assert.match(js, /--topbar-row1-local/);
});
