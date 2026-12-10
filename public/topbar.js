/**
 * 顶栏第一行的垂直中心，供右上角固定的「设置 / 右侧栏」按钮对齐。
 *
 * 传 .title-wrap 的 getBoundingClientRect()：顶栏是 align-items:center 的
 * flex 行，行里任何元素的几何中心都等于该行中心——所以不用知道顶栏
 * padding-top 与标题行高，副标题显示与否、字号变化都会自动跟随。
 *
 * 返回 0.5px 精度的 CSS 值；顶栏还没布局（高度 0 / 没有 rect）时返回
 * null，调用方跳过写入，别把 0 写进变量。
 */
export function rowCenterCss(rect) {
  const height = rect?.height || 0;
  if (!height) return null;
  const center = Math.round((rect.top + height / 2) * 2) / 2;
  return center.toFixed(1) + 'px';
}
