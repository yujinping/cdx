/** 把会话里的 fileChange 条目汇总成按路径去重的变更列表。 */

export function changeKind(kind) {
  const k = typeof kind === 'string' ? kind : (kind?.type || 'update');
  if (k === 'add' || k === 'added') return { cls: 'k-added', letter: 'A', text: '新增' };
  if (k === 'delete' || k === 'deleted') return { cls: 'k-deleted', letter: 'D', text: '删除' };
  return { cls: 'k-modified', letter: 'M', text: '修改' };
}

export function collectChanges(order, items) {
  const map = new Map();
  for (const id of order) {
    const it = items.get(id);
    if (!it || it.type !== 'fileChange') continue;
    const status = it.status || 'inProgress';
    for (const c of it.changes || []) {
      if (!c?.path) continue;
      map.set(c.path, { path: c.path, kind: c.kind, status });
    }
  }
  return [...map.values()].sort((a, b) => a.path.localeCompare(b.path));
}
