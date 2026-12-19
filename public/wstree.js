// 左栏工作区树：按目录路径把扁平的「工作区 → 会话」列表推导成嵌套森林。
// 规则：真实工作区永远保留；合成目录只在分叉时显示（单子目录压平）；
// POSIX /、Windows 盘符、UNC 共享各自成森林，不显示合成总根与卷根。

function normPath(p) {
  let s = String(p || '').replace(/\\/g, '/');
  if (!s) return '';
  s = s.replace(/^([a-z]):/, (_, c) => c.toUpperCase() + ':');
  if (s.startsWith('//')) {
    s = '//' + s.slice(2).replace(/\/+/g, '/');
  } else {
    s = s.replace(/\/+/g, '/');
  }
  if (s === '/' || /^[A-Z]:\/$/.test(s)) return s;
  if (s.length > 1) s = s.replace(/\/+$/, '');
  return s;
}

function parsePath(p) {
  const s = normPath(p);
  if (!s) return null;
  if (/^[A-Z]:/.test(s)) {
    const drive = s.slice(0, 2);
    const rest = s.slice(2).replace(/^\/+/, '');
    return {
      volume: { key: drive, root: drive + '/', ci: true },
      segments: rest ? rest.split('/') : [],
    };
  }
  if (s.startsWith('//')) {
    const parts = s.slice(2).split('/').filter(Boolean);
    const root = '//' + parts.slice(0, 2).join('/');
    return {
      volume: { key: root.toLowerCase(), root, ci: true },
      segments: parts.slice(2),
    };
  }
  if (s.startsWith('/')) {
    return {
      volume: { key: '/', root: '/', ci: false },
      segments: s.slice(1).split('/').filter(Boolean),
    };
  }
  return {
    volume: { key: 'rel', root: '', ci: false },
    segments: s.split('/').filter(Boolean),
  };
}

function segKey(seg, volume) {
  return volume.ci ? seg.toLowerCase() : seg;
}

function segsKey(segments, volume) {
  return segments.map((seg) => segKey(seg, volume)).join('/');
}

function joinVolume(root, segments) {
  if (!segments.length) return root || '';
  if (!root) return segments.join('/');
  return root.endsWith('/') ? root + segments.join('/') : root + '/' + segments.join('/');
}

function syntheticNode(path, segments) {
  return {
    path,
    name: segments.length ? segments[segments.length - 1] : (path || ''),
    pinned: false,
    exists: true,
    threads: [],
    children: [],
    total: 0,
    synthetic: true,
  };
}

function compress(nodes) {
  const out = [];
  for (const node of nodes) {
    node.children = compress(node.children || []);
    if (node.synthetic && node.children.length === 1) out.push(node.children[0]);
    else out.push(node);
  }
  return out;
}

function convertNode(node) {
  const children = compress((node.children || []).map(convertNode));
  if (node.group) {
    return { ...node.group, children, total: 0, synthetic: false };
  }
  return {
    path: node.path,
    name: node.name,
    pinned: false,
    exists: true,
    threads: [],
    children,
    total: 0,
    synthetic: true,
  };
}

// 所有路径的最长公共目录前缀，按分隔符边界逐段比较；单条路径返回它本身。
export function commonDir(paths) {
  const list = (paths || []).map(normPath).filter(Boolean);
  if (!list.length) return '';
  if (list.length === 1) return list[0];
  const parsed = list.map(parsePath);
  const volume = parsed[0].volume;
  for (const p of parsed.slice(1)) {
    if (p.volume.key !== volume.key) return '';
  }
  let common = parsed[0].segments;
  for (const p of parsed.slice(1)) {
    let i = 0;
    while (
      i < common.length &&
      i < p.segments.length &&
      segKey(common[i], volume) === segKey(p.segments[i], volume)
    ) i++;
    common = common.slice(0, i);
  }
  if (!common.length) return volume.root;
  return joinVolume(volume.root, common);
}

// a 是 b 的严格目录祖先，按分隔符边界判断（/a 不是 /a/bc 的祖先）。
export function isAncestor(ancestor, path) {
  const a = parsePath(ancestor);
  const b = parsePath(path);
  if (!a || !b) return false;
  if (a.volume.key !== b.volume.key) return false;
  if (a.segments.length >= b.segments.length) return false;
  for (let i = 0; i < a.segments.length; i++) {
    if (segKey(a.segments[i], a.volume) !== segKey(b.segments[i], b.volume)) return false;
  }
  return true;
}

export function nodeTotal(node) {
  const own = node?.threads?.length || 0;
  const kids = node?.children || [];
  return own + kids.reduce((sum, child) => sum + nodeTotal(child), 0);
}

function applyTotals(node) {
  for (const child of node.children || []) applyTotals(child);
  node.total = nodeTotal(node);
}

export function buildWorkspaceTree(groups) {
  const volumes = new Map();
  for (const group of groups || []) {
    if (!group || !group.path) continue;
    const parsed = parsePath(group.path);
    if (!parsed) continue;
    const { volume, segments } = parsed;
    let vol = volumes.get(volume.key);
    if (!vol) {
      vol = {
        volume,
        root: { path: volume.root, children: [], synthetic: true },
        byKey: new Map(),
      };
      volumes.set(volume.key, vol);
    }
    if (!segments.length) {
      if (!vol.root.group) vol.root.group = { ...group };
      continue;
    }
    let cur = vol.root;
    const prefix = [];
    for (const seg of segments) {
      prefix.push(seg);
      const k = segsKey(prefix, volume);
      let node = vol.byKey.get(k);
      if (!node) {
        node = syntheticNode(joinVolume(volume.root, prefix), prefix);
        vol.byKey.set(k, node);
        cur.children.push(node);
      }
      cur = node;
    }
    if (cur.group) continue;
    cur.group = { ...group };
  }

  const forest = [];
  for (const vol of volumes.values()) {
    const root = convertNode(vol.root);
    if (!root.synthetic) {
      forest.push(root);
      continue;
    }
    let roots = root.children;
    if (roots.length === 1 && roots[0].synthetic) roots = roots[0].children;
    for (const node of roots) forest.push(node);
  }
  for (const node of forest) applyTotals(node);
  return forest;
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

// 是否有「可见且展开」的真实工作区：合成目录只是分组，展开它但子工作区
// 都收着时没有会话列表可看，不应显示「加载更多」。
export function hasExpandedWorkspace(nodes, isExpanded) {
  return (nodes || []).some((node) => {
    if (!isExpanded(node.path)) return false;
    if (!node.synthetic) return true;
    return hasExpandedWorkspace(node.children, isExpanded);
  });
}

/** 侧栏顶层节点键：工作区/合成目录的路径。 */
export function rowKey(node) {
  return node && node.path ? String(node.path) : '';
}

/** 顶层节点增/删/保留/移动的最小差集，供侧栏增量更新用。 */
export function diffRows(prevKeys, nextKeys) {
  const prev = Array.isArray(prevKeys) ? prevKeys.slice() : [];
  const next = Array.isArray(nextKeys) ? nextKeys.slice() : [];
  const prevSet = new Set(prev);
  const nextSet = new Set(next);
  const removed = [...prevSet].filter((k) => !nextSet.has(k));
  const added = [...nextSet].filter((k) => !prevSet.has(k));
  const kept = next.filter((k) => prevSet.has(k));
  const prevKept = prev.filter((k) => nextSet.has(k));
  const moved = kept.filter((k, i) => prevKept[i] !== k);
  return { removed, added, kept, moved };
}

/** 按侧栏视觉顺序（子目录在前、本层会话在后）展平会话 id。 */
export function treeFlatten(tree) {
  const ids = [];
  const walk = (nodes) => {
    for (const node of nodes || []) {
      walk(node.children);
      for (const t of node.threads || []) if (t && t.id) ids.push(t.id);
    }
  };
  walk(tree);
  return ids;
}
