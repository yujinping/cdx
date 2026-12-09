/* 图片预览的缩放/平移数学。纯函数，不碰 DOM，Node 单测可直接 import；
 * 浏览器里由 app.js 消费（契约见 docs/superpowers/specs/2026-12-10-lightbox-pinch-zoom.md §2）。
 * 坐标系约定：x/y 是图片相对预览区中心的平移量（px），anchor 也是相对中心的位置。
 */

export const MIN_SCALE = 1;
export const MAX_SCALE = 8;
/* 平移余量：图片边缘允许略微过头，避免“贴边”手感发死。 */
export const PAN_SLACK = 24;

export function clampScale(scale, min = MIN_SCALE, max = MAX_SCALE) {
  const n = Number(scale);
  if (!Number.isFinite(n) || n <= 0) return min;
  return Math.min(max, Math.max(min, n));
}

/** 以 anchor 为不动点把视图缩放到 nextScale；缩到 1x 及以下直接归位。 */
export function zoomAt(view, anchor, nextScale, { min = MIN_SCALE, max = MAX_SCALE } = {}) {
  const s = Number(view?.scale);
  const x = Number(view?.x) || 0;
  const y = Number(view?.y) || 0;
  const s2 = clampScale(nextScale, min, max);
  const px = Number(anchor?.x) || 0;
  const py = Number(anchor?.y) || 0;
  if (!Number.isFinite(s) || s <= 0) return { scale: s2, x: 0, y: 0 };
  if (s2 <= 1.0001) return { scale: 1, x: 0, y: 0 };
  return {
    scale: s2,
    x: px - ((px - x) / s) * s2,
    y: py - ((py - y) / s) * s2,
  };
}

/** 平移上限：图片超出视口部分的一半，加固定余量；图片比视口小时为 0。 */
export function panBounds({ width, height, scale, viewW, viewH, slack = PAN_SLACK } = {}) {
  const s = Number(scale) || 1;
  const w = Number(width) || 0;
  const h = Number(height) || 0;
  const vw = Number(viewW) || 0;
  const vh = Number(viewH) || 0;
  return {
    maxX: Math.max(0, (w * s - vw) / 2 + slack),
    maxY: Math.max(0, (h * s - vh) / 2 + slack),
  };
}

export function clampPan(view, bounds) {
  const maxX = Math.max(0, Number(bounds?.maxX) || 0);
  const maxY = Math.max(0, Number(bounds?.maxY) || 0);
  const x = Math.min(maxX, Math.max(-maxX, Number(view?.x) || 0));
  const y = Math.min(maxY, Math.max(-maxY, Number(view?.y) || 0));
  return { ...(view || {}), x, y };
}

/** 两指距离比 → 新 scale；起始距离为 0 时保持 startScale。 */
export function pinchScale(startScale, startDist, dist, { min = MIN_SCALE, max = MAX_SCALE } = {}) {
  const s1 = Number(startScale);
  const d0 = Number(startDist);
  const d1 = Number(dist);
  if (!Number.isFinite(s1) || s1 <= 0) return min;
  if (!Number.isFinite(d0) || d0 <= 0 || !Number.isFinite(d1) || d1 <= 0) {
    return clampScale(s1, min, max);
  }
  return clampScale((s1 * d1) / d0, min, max);
}

export function distance(a, b) {
  const dx = (Number(b?.x) || 0) - (Number(a?.x) || 0);
  const dy = (Number(b?.y) || 0) - (Number(a?.y) || 0);
  return Math.hypot(dx, dy);
}

export function midpoint(a, b) {
  return {
    x: ((Number(a?.x) || 0) + (Number(b?.x) || 0)) / 2,
    y: ((Number(a?.y) || 0) + (Number(b?.y) || 0)) / 2,
  };
}
