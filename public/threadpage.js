/* 会话历史的尾页优先分页与按 id 合并（纯函数，便于 Node 测试）。 */

/** `thread/turns/list` 的降序尾页参数；cursor 为空时取最新一页。 */
export function turnsPageParams(threadId, cursor = null, limit = 40) {
  const params = {
    threadId,
    limit,
    sortDirection: 'desc',
    itemsView: 'full',
  };
  if (cursor) params.cursor = cursor;
  return params;
}

/** desc 页是“新 → 旧”，渲染与内部状态统一用“旧 → 新”。不修改原响应。 */
export function pageTurnsAsc(page) {
  const data = Array.isArray(page?.data) ? page.data : [];
  return data.slice().reverse();
}

/** “加载更早”一页：放到当前已加载窗口前面，按 id 去重并优先保留当前版本。 */
export function mergeOlderTurns(current, older) {
  const base = Array.isArray(current) ? current.slice() : [];
  const seen = new Set(base.map((t) => t?.id).filter(Boolean));
  const prefix = [];
  for (const t of Array.isArray(older) ? older : []) {
    const id = t?.id;
    if (id && seen.has(id)) continue;
    if (id) seen.add(id);
    prefix.push(t);
  }
  return [...prefix, ...base];
}

/**
 * 自动同步拿到最新一页后，把它合进当前窗口。
 * 有重叠：保留更早的已加载轮次，更新同 id 轮次，再追加新轮次。
 * 无重叠：中间可能断了，整窗换成最新页，避免漏轮次。
 */
export function mergeLatestTurns(current, latest) {
  const cur = Array.isArray(current) ? current : [];
  const next = Array.isArray(latest) ? latest : [];
  if (!next.length) return { turns: cur.slice(), resetWindow: false };
  if (!cur.length) return { turns: next.slice(), resetWindow: true };

  const curIds = new Set(cur.map((t) => t?.id).filter(Boolean));
  const overlap = next.some((t) => t?.id && curIds.has(t.id));
  if (!overlap) return { turns: next.slice(), resetWindow: true };

  const byId = new Map();
  for (const t of next) if (t?.id && !byId.has(t.id)) byId.set(t.id, t);
  const turns = cur.map((t) => (t?.id && byId.get(t.id)) || t);
  const seen = new Set(turns.map((t) => t?.id).filter(Boolean));
  for (const t of next) {
    if (!t?.id || seen.has(t.id)) continue;
    seen.add(t.id);
    turns.push(t);
  }
  return { turns, resetWindow: false };
}

/** 分支行/标签用的轮次数：还有更早页时带 `+`，避免为了总数拉全量历史。 */
export function turnCountText(count, hasMore = false) {
  const n = Number(count) || 0;
  if (n < 1) return '';
  return `${n}${hasMore ? '+' : ''}`;
}

/** 浏览器里最多保留已加载的轮次数（3 页）；普通会话（30–60 轮）永不触发。 */
export const HISTORY_WINDOW_TURNS = 120;

/**
 * 已加载窗口上限：超过 limit 时从最新（尾部）裁掉，保留用户正在看的旧端。
 * running 为真或活跃轮次落在裁剪区时不裁，避免拆掉正在流式写入的轮次。
 */
export function trimWindowTurns(turns, { limit = HISTORY_WINDOW_TURNS, running = false, activeTurnId = null } = {}) {
  const list = Array.isArray(turns) ? turns.slice() : [];
  const max = Math.max(1, Number(limit) || HISTORY_WINDOW_TURNS);
  if (list.length <= max || running) return { turns: list, trimmed: [] };
  if (activeTurnId) {
    const idx = list.findIndex((t) => t?.id === activeTurnId);
    if (idx >= max) return { turns: list, trimmed: [] };
  }
  return { turns: list.slice(0, max), trimmed: list.slice(max) };
}

/** 轮次列表瘦身：只保留 id/status，不保留 turn.items 正文副本。 */
export function slimTurns(turns) {
  const out = [];
  for (const t of Array.isArray(turns) ? turns : []) {
    if (!t?.id) continue;
    out.push({ id: t.id, status: t.status });
  }
  return out;
}
