// 会话区 tab 栏里的文件标签：文件预览（view:）与改动预览（diff:）。
// 它们与「会话」「产物」在同一个 tab 栏里，区别是这两种标签可以关闭。

import { escapeHtml as esc } from './md.js';

/**
 * 会话区文件标签的 HTML。外层容器承担 role=tab 与高亮横线，里面分成
 * label 按钮与关闭按钮两段（按钮不能嵌套按钮）。
 * @param {{id:string, kind:string, title:string, path?:string}} tab
 * @param {{active?:boolean}} opts
 */
export function convoTabHtml(tab, { active = false } = {}) {
  const id = esc(tab?.id || '');
  const title = esc(tab?.title || '');
  const hint = esc(tab?.path || tab?.title || '');
  return `<div class="agent-tab agent-tab-file${active ? ' is-active' : ''}" role="tab" data-id="${id}" aria-selected="${active}">
      <button type="button" class="agent-tab-label" data-act="tab-file" data-id="${id}" title="${hint}"><span class="agent-tab-name">${title}</span></button>
      <button type="button" class="agent-tab-x" data-close="${id}" title="关闭 ${title}" aria-label="关闭 ${title}">✕</button>
    </div>`;
}

/**
 * 关掉 index 处的标签后该选谁：先看后一个（移除后挪到 index 的那位），
 * 没有就看前一个；都没有返回空串。传入的是移除之后的列表。
 */
export function convoTabAfterClose(tabs, index) {
  const list = Array.isArray(tabs) ? tabs : [];
  const next = list[index] || list[index - 1] || null;
  return next ? next.id : '';
}
