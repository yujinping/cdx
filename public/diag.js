/* 浏览器侧内存诊断快照（纯函数，便于 Node 测试）。 */

export function diagSnapshot({ state = {}, markdownCache = null, doc = null } = {}) {
  const d = doc || (typeof document !== 'undefined' ? document : null);
  const items = state.items instanceof Map ? state.items : new Map();
  return {
    threadId: state.threadId || null,
    turns: Array.isArray(state.historyTurns) ? state.historyTurns.length : 0,
    items: items.size,
    domItemNodes: d ? d.querySelectorAll('#messages .item').length : 0,
    documentNodes: d ? d.getElementsByTagName('*').length : 0,
    markdownCache: {
      entries: markdownCache ? markdownCache.size : 0,
      chars: markdownCache && typeof markdownCache.chars === 'function' ? markdownCache.chars() : 0,
    },
    pendingPaint: state.pendingPaint instanceof Set ? state.pendingPaint.size : 0,
    trimmed: !!state.historyTailTrimmed,
  };
}
