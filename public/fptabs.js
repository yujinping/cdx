// 右侧栏标签页的 HTML。文件树、变更和横屏对话都是常驻页，
// 不给关闭按钮；文件预览按需打开，可关闭。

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

export function tabClosable(kind) {
  // 文件树、变更与横屏「对话」都是常驻页：没有关闭按钮，中键等入口也忽略。
  return kind !== 'files' && kind !== 'changes' && kind !== 'chat';
}

const FP_FIXED_KINDS = ['chat', 'changes', 'files'];

/* 固定标签按「对话、变更、文件」排列，预览连续排在后面；各组内部保持原有顺序。 */
export function orderFpTabs(tabs) {
  const list = Array.isArray(tabs) ? tabs : [];
  const isPreview = (tab) => tab?.kind === 'view' || tab?.kind === 'diff';
  const fixed = FP_FIXED_KINDS.flatMap((kind) => list.filter((tab) => tab?.kind === kind));
  const previews = list.filter(isPreview);
  const others = list.filter((tab) => !FP_FIXED_KINDS.includes(tab?.kind) && !isPreview(tab));
  return [...fixed, ...previews, ...others];
}

/**
 * @param {{id:string, kind:string, title:string}} tab
 * @param {{active?:boolean, count?:number}} opts count 仅「变更」标签用
 */
export function tabHtml(tab, { active = false, count = 0 } = {}) {
  const badge = tab.kind === 'changes'
    ? `<span id="fp-change-count" class="fp-count"${count ? '' : ' hidden'}>${Number(count) || 0}</span>`
    : '';
  const close = tabClosable(tab.kind)
    ? `
      <button type="button" class="fp-tab-x" data-close="${esc(tab.id)}"
              title="关闭 ${esc(tab.title)}" aria-label="关闭 ${esc(tab.title)}">✕</button>`
    : '';
  return `<div class="fp-tab${active ? ' active' : ''}${tabClosable(tab.kind) ? '' : ' no-x'}" data-id="${esc(tab.id)}" role="tab" aria-selected="${active}">
      <button type="button" class="fp-tab-label" data-activate="${esc(tab.id)}" title="${esc(tab.title)}"
              tabindex="${active ? '0' : '-1'}">${esc(tab.title)}${badge}</button>${close}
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
