// 侧栏「视图选项」菜单：分组标题 + 单选 + 动作项。
// 只拼 HTML / 做排序，不碰 DOM，方便 node --test 直接跑。

import {
  normalizeWorkspaceSessionLimit,
  WORKSPACE_SESSION_LIMIT_COUNTS,
} from './threadwindow.js';

const svg = (body, extra = '') =>
  `<svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true" ${extra}>${body}</svg>`;

const CLOCK = svg('<circle cx="8" cy="8" r="5.6" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M8 4.8V8l2.2 1.6" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>');
const SORT = svg('<path d="M5 3.4v9.2M2.7 10.3 5 12.6l2.3-2.3M11 12.6V3.4M8.7 5.7 11 3.4l2.3 2.3" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>');
const ARCHIVE = svg('<path d="M3.4 6.2h9.2M4.4 6.2v6.4h7.2V6.2M6.2 4h3.6l1.1 2.2H5.1z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/>');
const REFRESH = svg('<path d="M12.6 8A4.6 4.6 0 1 1 11 4.5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/><path d="M12.8 2.6v2.6h-2.6" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>');
const WORKSPACE = svg('<path d="M2.6 5.1c0-.7.5-1.2 1.2-1.2h2.6l1.2 1.4h4.6c.7 0 1.2.5 1.2 1.2v4.9c0 .7-.5 1.2-1.2 1.2H3.8c-.7 0-1.2-.5-1.2-1.2z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/>');
const TREE = svg('<path d="M4.6 3.2v9.6M4.6 5.4h3.4M4.6 10.4h3.4M8 4.4h3.8M8 9.4h3.8" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/>');
const ATTENTION = svg('<circle cx="8" cy="8" r="5.6" fill="none" stroke="currentColor" stroke-width="1.3"/><circle cx="8" cy="8" r="2.2" fill="currentColor"/>');

function radioItem({ act, value, label, icon, checked }) {
  return `<button type="button" class="ws-menu-item" role="menuitemradio" data-act="${act}" data-value="${value}" aria-checked="${checked ? 'true' : 'false'}">
    <span class="ws-menu-ico" aria-hidden="true">${icon}</span>
    <span class="ws-menu-label">${label}</span>
    <span class="ws-menu-check" aria-hidden="true">✓</span>
  </button>`;
}

function actionItem({ act, label, icon }) {
  return `<button type="button" class="ws-menu-item act" role="menuitem" data-act="${act}">
    <span class="ws-menu-ico" aria-hidden="true">${icon}</span>
    <span class="ws-menu-label">${label}</span>
  </button>`;
}

function submenuItem({ act, label, icon }) {
  return `<button type="button" class="ws-menu-item" role="menuitem" data-act="${act}" aria-haspopup="menu">
    <span class="ws-menu-ico" aria-hidden="true">${icon}</span>
    <span class="ws-menu-label">${label}</span>
    <span class="ws-menu-more" aria-hidden="true">›</span>
  </button>`;
}

function countItem({ value, checked }) {
  return `<button type="button" class="ws-menu-item" role="menuitemradio" data-act="session-limit-count" data-value="${value}" aria-checked="${checked ? 'true' : 'false'}">
    <span class="ws-menu-num" aria-hidden="true">${value}</span>
    <span class="ws-menu-label">${value} 条</span>
    <span class="ws-menu-check" aria-hidden="true">✓</span>
  </button>`;
}

/**
 * 视图选项菜单的完整 HTML。
 * @param {{sort?:'updated'|'name', archived?:boolean, view?:'workspace'|'tree'|'attention', sessionLimit?:{enabled?:boolean,count?:number}, sessionLimitPanel?:boolean}} opts
 */
export function menuHtml({ sort = 'updated', archived = false, view = 'tree', sessionLimit, sessionLimitPanel = false } = {}) {
  const limit = normalizeWorkspaceSessionLimit(sessionLimit);
  if (sessionLimitPanel) {
    return [
      '<div class="ws-menu-head">每个工作区显示数量</div>',
      ...WORKSPACE_SESSION_LIMIT_COUNTS.map((value) => countItem({ value, checked: limit.count === value })),
      '<div class="ws-menu-sep" role="separator"></div>',
      actionItem({ act: 'session-limit-disable', label: '关闭上限', icon: WORKSPACE }),
    ].join('\n');
  }
  return [
    '<div class="ws-menu-head">显示方式</div>',
    radioItem({ act: 'view', value: 'workspace', label: '按工作区', icon: WORKSPACE, checked: view === 'workspace' }),
    radioItem({ act: 'view', value: 'tree', label: '按工作区树', icon: TREE, checked: view === 'tree' }),
    radioItem({ act: 'view', value: 'attention', label: '关注', icon: ATTENTION, checked: view === 'attention' }),
    '<div class="ws-menu-sep" role="separator"></div>',
    '<div class="ws-menu-head">每个工作区会话上限</div>',
    submenuItem({
      act: 'session-limit-open',
      label: limit.enabled ? `已启用 · ${limit.count} 条` : '启用上限',
      icon: WORKSPACE,
    }),
    '<div class="ws-menu-sep" role="separator"></div>',
    '<div class="ws-menu-head">排序方式</div>',
    radioItem({ act: 'sort', value: 'updated', label: '最近更新', icon: CLOCK, checked: sort !== 'name' }),
    radioItem({ act: 'sort', value: 'name', label: '按名称', icon: SORT, checked: sort === 'name' }),
    '<div class="ws-menu-sep" role="separator"></div>',
    '<div class="ws-menu-head">筛选会话</div>',
    radioItem({ act: 'filter', value: 'hide', label: '隐藏已归档', icon: ARCHIVE, checked: !archived }),
    radioItem({ act: 'filter', value: 'only', label: '仅显示已归档', icon: ARCHIVE, checked: !!archived }),
    '<div class="ws-menu-sep" role="separator"></div>',
    actionItem({ act: 'refresh', label: '刷新会话', icon: REFRESH }),
  ].join('\n');
}

function defaultLabel(t) {
  return t?.name || (t?.preview || '').slice(0, 80) || '未命名会话';
}

/**
 * 组内会话排序。`updated` 保持服务端给的顺序（updated_at desc）；
 * `name` 按标题做中文/数字友好的本地化排序，返回新数组。
 */
export function sortThreads(list = [], mode = 'updated', labelOf = defaultLabel) {
  const copy = Array.isArray(list) ? list.slice() : [];
  if (mode !== 'name') return copy;
  return copy.sort((a, b) => String(labelOf(a) || '').localeCompare(String(labelOf(b) || ''), 'zh', {
    numeric: true, sensitivity: 'base',
  }));
}
