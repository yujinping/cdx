import test from 'node:test';
import assert from 'node:assert/strict';

import { rowCenterCss } from './topbar.js';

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
