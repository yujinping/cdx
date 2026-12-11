/* 右栏文件树的可见行计算。纯函数，DOM 由 app.js 负责：
 * treeRows 把「目录缓存 + 展开集合」摊平成按渲染顺序排列的行，
 * treeKey 给这些行生成签名，内容没变时上层可以跳过整树重绘。 */

export function treeRows(cache, root, expanded, depth = 0) {
  const entries = cache.get(root);
  if (!entries) return [];
  const rows = [];
  for (const entry of entries) {
    rows.push({ entry, depth });
    if (entry.type === 'dir' && expanded.has(entry.path)) {
      rows.push(...treeRows(cache, entry.path, expanded, depth + 1));
    }
  }
  return rows;
}

export function treeKey(rows) {
  return rows.map(({ entry, depth }) => `${entry.path}|${entry.type}@${depth}`).join('\n');
}
