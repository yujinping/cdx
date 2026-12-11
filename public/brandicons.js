// 左栏品牌行图标：与顶栏 .icon-btn 的 16px 线条 SVG 同规格（尺寸与描边由 CSS 控制）。

const MOON_SVG = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20.5 14.6A8.2 8.2 0 0 1 9.4 3.5 8.5 8.5 0 1 0 20.5 14.6Z"/></svg>';
const SUN_SVG = '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2.8v2M12 19.2v2M2.8 12h2M19.2 12h2M5.5 5.5l1.4 1.4M17.1 17.1l1.4 1.4M18.5 5.5l-1.4 1.4M6.9 17.1l-1.4 1.4"/></svg>';

/** 主题按钮图标：浅色太阳，其余（深色 / 系统）月亮。 */
export function themeIcon(theme) {
  return theme === 'light' ? SUN_SVG : MOON_SVG;
}

// 右栏开关：关闭时窄条在右（面板在右），打开时换成左栏那款窄条在左的镜像图标。
const PANEL_CLOSED_SVG = '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><path d="M15.5 4.5v15"/></svg>';
const PANEL_OPEN_SVG = '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><path d="M8.5 4.5v15"/></svg>';

/** 右栏开关图标：打开时用左栏同款镜像面板。 */
export function panelIcon(open) {
  return open ? PANEL_OPEN_SVG : PANEL_CLOSED_SVG;
}
