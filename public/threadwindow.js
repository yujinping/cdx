import { orderThreads, threadActivityTime } from './threadorder.js';

export const WORKSPACE_SESSION_LIMIT_COUNTS = [5, 10, 15, 20];

export function normalizeWorkspaceSessionLimit(value) {
  const count = Number(value?.count);
  return {
    enabled: value?.enabled === true,
    count: WORKSPACE_SESSION_LIMIT_COUNTS.includes(count) ? count : 10,
  };
}

export function workspaceSessionWindow(list = [], value, currentId = '') {
  const threads = Array.isArray(list) ? list : [];
  const config = normalizeWorkspaceSessionLimit(value);
  if (!config.enabled) return { threads: threads.slice(), omitted: 0 };

  const ranked = threads
    .map((thread, index) => ({ index, at: threadActivityTime(thread) }))
    .sort((a, b) => b.at - a.at || a.index - b.index);
  const selected = new Set(ranked.slice(0, config.count).map((row) => row.index));
  const current = currentId ? threads.findIndex((thread) => thread.id === currentId) : -1;
  if (current >= 0 && !selected.has(current)) selected.add(current);
  while (selected.size > config.count) {
    const oldest = [...selected]
      .filter((index) => index !== current)
      .sort((a, b) => threadActivityTime(threads[a]) - threadActivityTime(threads[b]) || a - b)[0];
    selected.delete(oldest);
  }
  const visible = threads.filter((_, index) => selected.has(index));
  return { threads: visible, omitted: threads.length - visible.length };
}

export function workspaceThreadView(list = [], { limit, sort = 'updated', currentId = '', labelOf } = {}) {
  const threads = Array.isArray(list) ? list : [];
  const window = workspaceSessionWindow(threads, limit, currentId);
  return {
    threads: orderThreads(window.threads, sort, labelOf),
    total: threads.length,
    omitted: window.omitted,
  };
}

export function workspaceSessionCount(node = {}) {
  const shown = Number.isFinite(node.total) ? node.total : (node.threads?.length || 0);
  const ownCandidate = Number.isFinite(node.candidateTotal) ? node.candidateTotal : (node.threads?.length || 0);
  const candidate = ownCandidate + (node.children || []).reduce((sum, child) => sum + workspaceSessionCount(child).candidate, 0);
  const truncated = candidate > shown;
  return {
    shown,
    candidate,
    truncated,
    label: truncated ? `${shown}/${candidate}` : String(shown),
    title: truncated ? `当前显示 ${shown} 条，共 ${candidate} 条；关闭每个工作区会话上限可查看其余会话` : '',
  };
}
