const TIME_FIELDS = ['updatedAt', 'createdAt', 'firstMessageAt'];

function stamp(value) {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

export function threadActivityTime(thread = {}) {
  return Math.max(0, ...TIME_FIELDS.map((key) => stamp(thread[key])));
}

export function mergeThreadRecord(prev, next) {
  if (!prev) return next;
  if (!next) return prev;
  const out = { ...prev, ...next };
  for (const key of ['cwd', 'name', 'preview', ...TIME_FIELDS]) {
    if (next[key] == null || next[key] === '') out[key] = prev[key];
  }
  for (const key of TIME_FIELDS) {
    const value = Math.max(stamp(prev[key]), stamp(next[key]));
    if (value) out[key] = value;
  }
  return out;
}

export function normalizeThreads(list = []) {
  const rows = [];
  const at = new Map();
  for (const thread of Array.isArray(list) ? list : []) {
    if (!thread?.id) continue;
    const index = at.get(thread.id);
    if (index == null) {
      at.set(thread.id, rows.length);
      rows.push(thread);
    } else {
      rows[index] = mergeThreadRecord(rows[index], thread);
    }
  }
  return rows;
}

export function orderThreads(list = [], mode = 'updated', labelOf = (thread) => thread?.name || '') {
  const rows = (Array.isArray(list) ? list : []).map((thread, index) => ({ thread, index }));
  if (mode === 'name') {
    rows.sort((a, b) => String(labelOf(a.thread) || '').localeCompare(String(labelOf(b.thread) || ''), 'zh', {
      numeric: true, sensitivity: 'base',
    }) || a.index - b.index);
  } else {
    rows.sort((a, b) => threadActivityTime(b.thread) - threadActivityTime(a.thread) || a.index - b.index);
  }
  return rows.map((row) => row.thread);
}
