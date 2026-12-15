function linesBefore(text, offset) {
  let lines = 1;
  for (let i = 0; i < offset; i++) if (text.charCodeAt(i) === 10) lines++;
  return lines;
}

export function lineRangeAtOffsets(text = '', start = 0, end = start) {
  const value = String(text);
  const a = Math.max(0, Math.min(value.length, Math.min(Number(start) || 0, Number(end) || 0)));
  const b = Math.max(a, Math.min(value.length, Math.max(Number(start) || 0, Number(end) || 0)));
  return { startLine: linesBefore(value, a), endLine: linesBefore(value, b) };
}

export function codeMirrorSelection(editor) {
  if (!editor?.somethingSelected?.()) return null;
  const selection = editor.listSelections?.()[0];
  const text = editor.getSelection?.() || '';
  if (!selection || !text) return null;
  return {
    text,
    startLine: Math.min(selection.anchor.line, selection.head.line) + 1,
    endLine: Math.max(selection.anchor.line, selection.head.line) + 1,
  };
}

export function workspaceRelativePath(path, cwd = '') {
  const value = String(path || '');
  const root = String(cwd || '').replace(/[\\/]+$/, '');
  if (!value || !root) return null;
  const absolute = /^(?:[A-Za-z]:[\\/]|[\\/])/.test(value);
  if (!absolute) return value.split(/[\\/]/).includes('..') ? null : value.replace(/^\.\/+/, '');
  for (const separator of ['/', '\\']) {
    if (value.startsWith(root + separator)) return value.slice(root.length + 1);
  }
  return null;
}

function inlineCode(text) {
  const runs = text.match(/`+/g) || [];
  const fence = '`'.repeat(Math.max(0, ...runs.map((run) => run.length)) + 1);
  const pad = fence.length > 1 || text.startsWith('`') || text.endsWith('`') ? ' ' : '';
  return `${fence}${pad}${text}${pad}${fence}`;
}

export function formatSourceReference(path, cwd, startLine, endLine = startLine) {
  const relative = workspaceRelativePath(path, cwd);
  if (!relative) return null;
  const first = Math.max(1, Number(startLine) || 1);
  const last = Math.max(first, Number(endLine) || first);
  const range = first === last ? `${first}` : `${first}-${last}`;
  return inlineCode(`${relative}:${range}`);
}

export function insertReferenceIntoDraft(value, start, end, reference) {
  const text = String(value || '');
  const a = Math.max(0, Math.min(text.length, Number(start) || 0));
  const b = Math.max(a, Math.min(text.length, Number(end) || a));
  const before = text.slice(0, b);
  const after = text.slice(b);
  const pad = before && !/\s$/.test(before) ? ' ' : '';
  const inserted = `${pad}${reference} `;
  return { value: before + inserted + after, caret: (before + inserted).length };
}
