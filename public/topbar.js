/**
 * 顶栏第一行的垂直中心，供右上角固定的「设置 / 右侧栏」按钮对齐。
 *
 * 传 .title-wrap 的 getBoundingClientRect()：顶栏是 align-items:center 的
 * flex 行，行里任何元素的几何中心都等于该行中心——所以不用知道顶栏
 * padding-top 与标题行高，副标题显示与否、字号变化都会自动跟随。
 *
 * 取整到 1px：固定定位图标按钮（设置 / 右侧栏 / 收起后的胶囊）若落在
 * 半像素上，1x 屏抗锯齿会把 1.7 描边摊成两行浅色，看起来比左栏品牌行
 * 图标细。取整后所有图标都在整像素上渲染，线宽观感一致。
 * 顶栏还没布局（高度 0 / 没有 rect）时返回 null，调用方跳过写入，别把 0
 * 写进变量。
 */
export function rowCenterCss(rect) {
  const height = rect?.height || 0;
  if (!height) return null;
  return Math.round(rect.top + height / 2) + 'px';
}

/** 行中心相对容器顶边的偏移，供同处顶部的流式元素共用。 */
export function localRowCenterCss(rect, originRect) {
  const height = rect?.height || 0;
  if (!height || !originRect) return null;
  return rowCenterCss({ top: rect.top - originRect.top, height });
}
