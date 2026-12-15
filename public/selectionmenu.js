const BLOCKED_SELECTOR = 'button, .msg-role, .msg-actions, .card-head, .diff-head, .out-fold > summary';

function elementOf(node) {
  if (!node) return null;
  return node.nodeType === 3 ? node.parentElement : node;
}

export function selectionSnapshot(range, root, isBlocked = (node) => Boolean(node?.closest?.(BLOCKED_SELECTOR))) {
  if (!range || range.collapsed || !root || typeof range.toString !== 'function') return null;
  const common = range.commonAncestorContainer;
  if (!common || !root.contains(common)) return null;
  if (isBlocked(elementOf(range.startContainer)) || isBlocked(elementOf(range.endContainer))) return null;
  const text = range.toString();
  return text.trim() ? { text } : null;
}

export function selectionMenuItems(snapshot, { copy, quote }) {
  if (!snapshot?.text) return [];
  return [
    { label: '复制', action: () => copy(snapshot.text) },
    { label: '引用', action: () => quote(snapshot.text) },
  ];
}
