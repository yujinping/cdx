import test from 'node:test';
import assert from 'node:assert/strict';

import { rowCenterCss } from './topbar.js';

test('标题行中心：桌面有副标题（12 + 35/2）', () => {
  assert.equal(rowCenterCss({ top: 12, height: 35 }), '29.5px');
});

test('标题行中心：桌面无副标题（12 + 22/2）', () => {
  assert.equal(rowCenterCss({ top: 12, height: 22 }), '23.0px');
});

test('标题行中心：手机（14 + 22/2）', () => {
  assert.equal(rowCenterCss({ top: 14, height: 22 }), '25.0px');
});

test('取 0.5px 精度，不输出长小数', () => {
  assert.equal(rowCenterCss({ top: 13.6, height: 35 }), '31.0px');
  assert.equal(rowCenterCss({ top: 13.9, height: 35 }), '31.5px');
});

test('顶栏未布局（高度 0 / 没有 rect）返回 null，调用方跳过写入', () => {
  assert.equal(rowCenterCss({ top: 0, height: 0 }), null);
  assert.equal(rowCenterCss(undefined), null);
  assert.equal(rowCenterCss(null), null);
});
