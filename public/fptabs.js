// 右侧栏标签页的 HTML。右栏只剩常驻页（文件、变更、横屏对话），没有可关闭标签；
// 文件预览 / 改动预览已经搬到会话区 tab 栏（见 convo-tabs.js）。

import { escapeHtml as esc } from './md.js';

export function fileTabPath(tab, cwd = '') {
  if (!tab || (tab.kind !== 'view' && tab.kind !== 'diff')) return null;
  const path = String(tab.path || '');
  if (!path) return null;
  if (/^(?:[A-Za-z]:[\\/]|[\\/]{2}|\/)/.test(path)) return path;
  if (!cwd) return null;
  if (path.split(/[\\/]/).includes('..')) return null;
  return `${String(cwd).replace(/[\\/]+$/, '')}/${path.replace(/^\.\/+/, '')}`;
}

const FP_FIXED_KINDS = ['chat', 'changes', 'files'];

/* 固定标签按「对话、变更、文件」排列；其它意外来的标签接在后面。 */
export function orderFpTabs(tabs) {
  const list = Array.isArray(tabs) ? tabs : [];
  const fixed = FP_FIXED_KINDS.flatMap((kind) => list.filter((tab) => tab?.kind === kind));
  const others = list.filter((tab) => !FP_FIXED_KINDS.includes(tab?.kind));
  return [...fixed, ...others];
}

/**
 * @param {{id:string, kind:string, title:string}} tab
 * @param {{active?:boolean, count?:number}} opts count 仅「变更」标签用
 */
export function tabHtml(tab, { active = false, count = 0 } = {}) {
  const badge = tab.kind === 'changes'
    ? `<span id="fp-change-count" class="fp-count"${count ? '' : ' hidden'}>${Number(count) || 0}</span>`
    : '';
  return `<div class="fp-tab${active ? ' active' : ''} no-x" data-id="${esc(tab.id)}" role="tab" aria-selected="${active}">
      <button type="button" class="fp-tab-label" data-activate="${esc(tab.id)}" title="${esc(tab.title)}"
              tabindex="${active ? '0' : '-1'}">${esc(tab.title)}${badge}</button>
    </div>`;
}

/**
 * 右栏默认激活的标签：已保存偏好可用就用它；否则优先「文件」，再「变更」，
 * 最后退回第一个标签。空列表返回空串。
 */
export function defaultFpTab(tabs, saved = '') {
  const list = Array.isArray(tabs) ? tabs : [];
  if (saved && list.some((t) => t.id === saved)) return saved;
  if (list.some((t) => t.id === 'files')) return 'files';
  if (list.some((t) => t.id === 'changes')) return 'changes';
  return list[0]?.id || '';
}
