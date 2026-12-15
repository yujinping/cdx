// 右侧栏标签页的 HTML。文件树是常驻页，不给关闭按钮；
// 改动 / 文件预览是按需打开的，可关闭。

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
  // 文件树与横屏「对话」都是常驻页：没有关闭按钮，中键等入口也忽略。
  return kind !== 'files' && kind !== 'chat';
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
