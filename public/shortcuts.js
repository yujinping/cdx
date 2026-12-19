/* 键盘会话切换的纯函数（Node 可测）。 */

/** 按给定顺序取当前会话的上一个/下一个；到边界不循环，返回 null。 */
export function neighborSession(ids, currentId, delta) {
  const list = Array.isArray(ids) ? ids : [];
  if (!list.length) return null;
  const step = Number(delta) < 0 ? -1 : 1;
  const idx = list.indexOf(currentId);
  if (idx < 0) return step < 0 ? list[list.length - 1] : list[0];
  const next = idx + step;
  if (next < 0 || next >= list.length) return null;
  return list[next];
}
