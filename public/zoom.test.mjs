import test from 'node:test';
import assert from 'node:assert/strict';

import {
  MIN_SCALE, MAX_SCALE, clampScale, zoomAt, panBounds, clampPan, pinchScale,
  distance, midpoint,
} from './zoom.js';

test('clampScale：夹到 1–8，非法值退化为 1', () => {
  assert.equal(clampScale(0.5), 1);
  assert.equal(clampScale(1), 1);
  assert.equal(clampScale(3.2), 3.2);
  assert.equal(clampScale(99), MAX_SCALE);
  assert.equal(clampScale(NaN), 1);
  assert.equal(clampScale(undefined), 1);
  assert.equal(clampScale('2.5'), 2.5);
});

test('zoomAt：锚点位置保持不变', () => {
  // 1x、无平移，锚点在中心右侧 100 / 下 50，放大到 2x
  const v = zoomAt({ scale: 1, x: 0, y: 0 }, { x: 100, y: 50 }, 2);
  assert.deepEqual(v, { scale: 2, x: -100, y: -50 });
  // 锚点下方的图片点在缩放前后都落在同一屏幕位置
  const p = 100; // 图片坐标
  assert.equal(v.x + p * v.scale, 100);
  const q = 50;
  assert.equal(v.y + q * v.scale, 50);
});

test('zoomAt：已有平移时依然以锚点为不动点', () => {
  const before = { scale: 2, x: -100, y: -50 };
  const after = zoomAt(before, { x: 0, y: 0 }, 4);
  // 屏幕中心对应的图片坐标
  const p = -before.x / before.scale;
  const q = -before.y / before.scale;
  assert.equal(after.x + p * after.scale, 0);
  assert.equal(after.y + q * after.scale, 0);
});

test('zoomAt：缩到 1x 及以下直接归位', () => {
  assert.deepEqual(zoomAt({ scale: 4, x: -300, y: 120 }, { x: 10, y: 10 }, 1), { scale: 1, x: 0, y: 0 });
  assert.deepEqual(zoomAt({ scale: 4, x: -300, y: 120 }, { x: 10, y: 10 }, 0.3), { scale: 1, x: 0, y: 0 });
});

test('zoomAt：上限 8x，非法 view 不炸', () => {
  assert.equal(zoomAt({ scale: 4, x: 0, y: 0 }, { x: 0, y: 0 }, 100).scale, 8);
  assert.deepEqual(zoomAt(null, { x: 1, y: 2 }, 2).scale, 2);
  assert.deepEqual(zoomAt({ scale: 0, x: 5, y: 5 }, { x: 0, y: 0 }, 2), { scale: 2, x: 0, y: 0 });
});

test('panBounds：图片小于视口时上限为 0，超出部分的一半加余量', () => {
  assert.deepEqual(panBounds({ width: 400, height: 300, scale: 1, viewW: 800, viewH: 600 }), { maxX: 0, maxY: 0 });
  assert.deepEqual(panBounds({ width: 800, height: 600, scale: 2, viewW: 800, viewH: 600 }), { maxX: 424, maxY: 324 });
  const b = panBounds({ width: 400, height: 300, scale: 2, viewW: 800, viewH: 600 });
  assert.equal(b.maxX, 24);
  assert.equal(b.maxY, 24);
  // 宽 1000, s=2 → 2000，视口 800 → (2000-800)/2 + 24 = 624
  assert.equal(panBounds({ width: 1000, height: 100, scale: 2, viewW: 800, viewH: 600 }).maxX, 624);
});

test('clampPan：按上限夹住，缺省值与空值安全', () => {
  const v = clampPan({ scale: 2, x: -999, y: 999 }, { maxX: 100, maxY: 50 });
  assert.deepEqual(v, { scale: 2, x: -100, y: 50 });
  assert.deepEqual(clampPan({ scale: 2, x: 10, y: 10 }, {}), { scale: 2, x: 0, y: 0 });
  assert.deepEqual(clampPan(null, null), { x: 0, y: 0 });
});

test('pinchScale：按两指距离比缩放并夹到 1–8', () => {
  assert.equal(pinchScale(1, 80, 160), 2);
  assert.equal(pinchScale(2, 100, 100), 2);
  assert.equal(pinchScale(4, 100, 300), 8);
  assert.equal(pinchScale(1, 100, 10), 1);
  assert.equal(pinchScale(2, 0, 100), 2);      // 起始距离为 0 时保持原值
  assert.equal(pinchScale(2, 100, 0), 2);
});

test('distance / midpoint', () => {
  assert.equal(distance({ x: 0, y: 0 }, { x: 3, y: 4 }), 5);
  assert.deepEqual(midpoint({ x: 0, y: 0 }, { x: 10, y: 20 }), { x: 5, y: 10 });
  assert.equal(distance({ x: 1, y: 1 }, { x: 1, y: 1 }), 0);
});
