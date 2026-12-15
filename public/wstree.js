// 左栏工作区树：按目录路径把扁平的「工作区 → 会话」列表推导成嵌套树。
// 顺序即输入顺序（置顶块在前、保存顺序、当前目录、其余），兄弟保持相对顺序。

function normPath(p) {
  let s = String(p || '').replace(/\\/g, '/');
  if (s.length > 1) s = s.replace(/\/+$/, '');
  return s;
}

// a 是 b 的严格目录祖先，按分隔符边界判断（/a 不是 /a/bc 的祖先）。
export function isAncestor(ancestor, path) {
  const a = normPath(ancestor);
  const b = normPath(path);
  if (!a || !b || a === b) return false;
  const prefix = a.endsWith('/') ? a : a + '/';
  return b.length > prefix.length && b.startsWith(prefix);
}

export function nodeTotal(node) {
  const own = node?.threads?.length || 0;
  const kids = node?.children || [];
  return own + kids.reduce((sum, child) => sum + nodeTotal(child), 0);
}

export function buildWorkspaceTree(groups) {
  const seen = new Set();
  const nodes = [];
  for (const group of groups || []) {
    if (!group || !group.path || seen.has(group.path)) continue;
    seen.add(group.path);
    nodes.push({ ...group, children: [], total: 0 });
  }
  const roots = [];
  for (const node of nodes) {
    let parent = null;
    let parentLen = -1;
    for (const candidate of nodes) {
      if (candidate === node || !isAncestor(candidate.path, node.path)) continue;
      const len = normPath(candidate.path).length;
      if (len > parentLen) {
        parent = candidate;
        parentLen = len;
      }
    }
    if (parent) parent.children.push(node);
    else roots.push(node);
  }
  for (const node of nodes) node.total = nodeTotal(node);
  return roots;
}

// 返回父节点路径；根节点为 null；树里没有该路径为 undefined。
export function parentPath(roots, path) {
  const walk = (nodes, parent) => {
    for (const node of nodes || []) {
      if (node.path === path) return parent;
      const found = walk(node.children, node.path);
      if (found !== undefined) return found;
    }
    return undefined;
  };
  return walk(roots, null);
}
