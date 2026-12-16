// 左栏「关注」视图的纯函数：归组、已读队列与条数钳制。
// 不碰 DOM，方便 node --test 直接跑。

export const DEFAULT_READ_LIMIT = 3;
export const READ_LIMIT_OPTIONS = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9];

function normalizeLimit(value, fallback = DEFAULT_READ_LIMIT) {
  if (value == null) return fallback;
  const n = Number(value);
  if (!Number.isFinite(n)) return fallback;
  return Math.min(9, Math.max(0, Math.trunc(n)));
}

export function attentionReadLimitOf(settings) {
  return normalizeLimit(settings?.attentionReadLimit);
}

export function enqueueRead(queue, id, limit) {
  const max = normalizeLimit(limit);
  if (!id || max <= 0) return [];
  const src = Array.isArray(queue) ? queue : [];
  const next = src.filter((x) => x !== id);
  next.push(id);
  return next.slice(-max);
}

export function removeRead(queue, id) {
  if (!Array.isArray(queue)) return [];
  return queue.filter((x) => x !== id);
}

export function trimReadQueue(queue, limit) {
  const max = normalizeLimit(limit);
  if (max <= 0) return [];
  const src = Array.isArray(queue) ? queue : [];
  return src.slice(-max);
}

export function workspaceNameOf(path) {
  const raw = String(path || '');
  if (!raw) return '';
  const s = raw.replace(/\\/g, '/');
  if (/^\/+$/.test(s)) return '/';
  const parts = s.replace(/\/+$/, '').split('/');
  return parts[parts.length - 1] || '';
}

export function attentionGroups({
  threads = [],
  meta = {},
  currentId = null,
  readQueue = [],
  limit = DEFAULT_READ_LIMIT,
} = {}) {
  const list = Array.isArray(threads) ? threads.filter((t) => t && t.id) : [];
  const entry = (thread) => ({ thread, workspace: workspaceNameOf(thread.cwd) });
  const awaiting = [];
  const running = [];
  const unread = [];
  const higher = new Set();

  for (const thread of list) {
    const m = meta[thread.id] || {};
    if (m.awaiting) {
      awaiting.push(entry(thread));
      higher.add(thread.id);
    } else if (m.running) {
      running.push(entry(thread));
      higher.add(thread.id);
    } else if (m.unread && thread.id !== currentId) {
      unread.push(entry(thread));
      higher.add(thread.id);
    }
  }

  const read = [];
  const max = normalizeLimit(limit);
  if (max > 0) {
    const byId = new Map(list.map((thread) => [thread.id, thread]));
    const ids = [];
    const seen = new Set();
    for (const id of Array.isArray(readQueue) ? readQueue : []) {
      if (seen.has(id) || higher.has(id) || !byId.has(id)) continue;
      seen.add(id);
      ids.push(id);
    }
    for (const id of ids.slice(-max)) read.push(entry(byId.get(id)));
  }

  return [
    { key: 'awaiting', label: '等你处理', items: awaiting },
    { key: 'running', label: '运行中', items: running },
    { key: 'unread', label: '刚完成未看', items: unread },
    { key: 'read', label: '已读', items: read },
  ].filter((group) => group.items.length > 0);
}
