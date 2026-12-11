// Pure workspace ordering helpers shared by the sidebar UI and node tests.
// The persisted array keeps one invariant: pinned workspaces form the leading
// block (newest pin first), unpinned workspaces follow in manual order.

const DEFAULT_PINNED_MAX = 3;

function clampMax(max) {
  const n = Number(max);
  if (!Number.isFinite(n)) return DEFAULT_PINNED_MAX;
  return Math.min(9, Math.max(1, Math.trunc(n)));
}

export function pinnedMaxOf(settings) {
  const raw = settings?.pinnedMax;
  if (raw == null) return DEFAULT_PINNED_MAX;
  const n = Number(raw);
  if (!Number.isFinite(n)) return DEFAULT_PINNED_MAX;
  return clampMax(n);
}

export function pinWorkspace(list, path, max, now = Date.now()) {
  const src = Array.isArray(list) ? list : [];
  const limit = clampMax(max);
  const idx = src.findIndex((w) => w.path === path);
  if (idx >= 0 && src[idx].pinned) return { ok: true, list: src.slice(), evicted: 0 };

  let victim = -1;
  let oldest = 0;
  for (let i = 0; i < src.length; i++) {
    if (!src[i].pinned) continue;
    const at = Number(src[i].pinnedAt) || 0;
    if (victim < 0 || at <= oldest) {
      victim = i;
      oldest = at;
    }
  }
  const pinnedCount = src.filter((w) => w.pinned).length;
  const evicted = victim >= 0 && pinnedCount >= limit ? 1 : 0;

  const entry = idx >= 0 ? { ...src[idx] } : { path, addedAt: now };
  entry.pinned = true;
  entry.pinnedAt = now;
  const pinnedRest = [];
  const unpinnedRest = [];
  let victimEntry = null;
  for (let i = 0; i < src.length; i++) {
    if (i === idx) continue;
    if (i === victim && evicted) {
      victimEntry = { ...src[i] };
      delete victimEntry.pinned;
      delete victimEntry.pinnedAt;
      continue;
    }
    (src[i].pinned ? pinnedRest : unpinnedRest).push(src[i]);
  }
  const next = [entry, ...pinnedRest, ...(victimEntry ? [victimEntry] : []), ...unpinnedRest];
  return { ok: true, list: next, evicted };
}

export function unpinWorkspace(list, path) {
  const src = Array.isArray(list) ? list.slice() : [];
  const idx = src.findIndex((w) => w.path === path);
  if (idx < 0 || !src[idx].pinned) return { ok: true, list: src };
  const entry = { ...src[idx] };
  delete entry.pinned;
  delete entry.pinnedAt;
  const rest = src.filter((_, i) => i !== idx);
  const pinnedCount = rest.filter((w) => w.pinned).length;
  return {
    ok: true,
    list: [...rest.slice(0, pinnedCount), entry, ...rest.slice(pinnedCount)],
  };
}

export function moveWorkspace(list, from, to, after) {
  const src = Array.isArray(list) ? list : [];
  if (!Number.isInteger(from) || !Number.isInteger(to)) return { ok: false, error: '无效的拖动位置' };
  if (from < 0 || from >= src.length || to < 0 || to >= src.length) return { ok: false, error: '无效的拖动位置' };
  if (from === to) return { ok: true, list: src.slice() };
  const item = src[from];
  const target = src[to];
  if (Boolean(item.pinned) !== Boolean(target.pinned)) return { ok: false, error: '不能跨置顶块拖动' };
  const arr = src.slice();
  arr.splice(from, 1);
  const idx = arr.indexOf(target);
  if (idx < 0) return { ok: false, error: '无效的拖动位置' };
  arr.splice(idx + (after ? 1 : 0), 0, item);
  return { ok: true, list: arr };
}
