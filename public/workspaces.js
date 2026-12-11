/* 分支行「工作区」下拉的选项计算。纯函数，便于单测。
 * 已保存工作区按原顺序；隐藏的、目录不存在的跳过，但当前目录永远保留；
 * 当前目录不在列表里时追加到末尾，保证默认值总有对应项。 */

export function workspaceName(path) {
  const parts = String(path || '').split(/[\\/]+/).filter(Boolean);
  return parts.length ? parts[parts.length - 1] : String(path || '');
}

export function workspaceChoices(workspaces, current, hidden = []) {
  const skip = new Set(hidden || []);
  const seen = new Set();
  const out = [];
  const add = (path, exists) => {
    if (!path || seen.has(path)) return;
    const isCurrent = path === current;
    if (!exists && !isCurrent) return;
    if (skip.has(path) && !isCurrent) return;
    seen.add(path);
    out.push({ value: path, label: workspaceName(path), desc: path });
  };
  for (const w of workspaces || []) {
    if (!w || !w.path) continue;
    add(w.path, w.exists !== false);
  }
  add(current, true);
  return out;
}
