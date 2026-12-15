const MAX_LINE = 999999;
const URL_RE = /https?:\/\/[^\s<>"'，。；）)]+/gi;
const TOKEN_RE = /(?:[A-Za-z]:[\\/]|\.\.?[\\/]|[\\/])?[A-Za-z0-9_.@~-]+(?:[\\/][A-Za-z0-9_.@~-]+)*/g;
const QUOTE_RE = /"([^"\n]+)"|'([^'\n]+)'|“([^”\n]+)”|‘([^’\n]+)’/g;
const ROOT_NAMES = new Set(['makefile', 'gnumakefile', 'dockerfile', 'containerfile', 'license', 'readme', 'changelog']);

function rangesFor(re, text) {
  const out = [];
  re.lastIndex = 0;
  let m;
  while ((m = re.exec(text))) out.push([m.index, m.index + m[0].length]);
  return out;
}

function overlaps(ranges, start, end) {
  return ranges.some(([a, b]) => start < b && end > a);
}

function splitLine(raw) {
  const m = /^(.*?):(\d{1,6})$/.exec(raw);
  if (!m) return { path: raw, line: null };
  return { path: m[1], line: Number(m[2]) };
}

function looksLikePath(raw, { quoted = false } = {}) {
  const value = String(raw || '').trim();
  if (!value || value === '.' || value === '..' || /[\r\n\0]/.test(value)) return false;
  if (/^(?:https?|file):\/\//i.test(value) || /^mailto:/i.test(value)) return false;
  if (!/[\\/]/.test(value) && /^[^@\s]+@[^@\s]+$/.test(value)) return false;
  if (/^[^A-Za-z]:/.test(value) && value.includes(':')) return false;
  const sep = /[\\/]/.test(value);
  const base = value.replace(/\\/g, '/').split('/').pop() || '';
  if (quoted && value.includes(' ')) return sep && base.length > 0;
  if (sep) return base.length > 0 && !/^[.\\/]+$/.test(value);
  if (ROOT_NAMES.has(base.toLowerCase())) return true;
  const dot = base.lastIndexOf('.');
  return dot > 0 && dot < base.length - 1;
}

function pushCandidate(out, text, start, end, raw) {
  let a = start;
  let b = end;
  let value = raw;
  if (!value.startsWith('/') && !value.includes(':')) {
    while (value.endsWith('.')) {
      value = value.slice(0, -1);
      b -= 1;
    }
  }
  if (!/:\d{1,6}$/.test(value)) {
    const line = /^:(\d{1,6})(?!\d)/.exec(text.slice(b));
    if (line) {
      value += line[0];
      b += line[0].length;
    }
  }
  if (!looksLikePath(value)) return;
  const { path, line } = splitLine(value);
  if (!looksLikePath(path)) return;
  const label = text.slice(a, b);
  out.push({ start: a, end: b, path, line, label });
}

export function extractPlainFileRefs(text) {
  if (typeof text !== 'string' || !text) return [];
  const urls = rangesFor(URL_RE, text);
  const attrRanges = [];
  const found = [];
  QUOTE_RE.lastIndex = 0;
  let qm;
  while ((qm = QUOTE_RE.exec(text))) {
    const inner = qm[1] ?? qm[2] ?? qm[3] ?? qm[4] ?? '';
    const innerStart = qm.index + 1;
    const innerEnd = innerStart + inner.length;
    if (!inner || overlaps(urls, innerStart, innerEnd)) continue;
    if (qm.index > 0 && text[qm.index - 1] === '=') {
      attrRanges.push([qm.index, qm.index + qm[0].length]);
      continue;
    }
    pushCandidate(found, text, innerStart, innerEnd, inner);
  }

  const tokens = [];
  TOKEN_RE.lastIndex = 0;
  let m;
  while ((m = TOKEN_RE.exec(text))) {
    tokens.push({ start: m.index, end: m.index + m[0].length, raw: m[0] });
  }
  const splitSpaces = new Set();
  for (let i = 0; i < tokens.length - 1; i++) {
    const cur = tokens[i];
    const next = tokens[i + 1];
    if (!looksLikePath(cur.raw) || !looksLikePath(next.raw)) continue;
    if (!/^\s+$/.test(text.slice(cur.end, next.start))) continue;
    splitSpaces.add(i);
    splitSpaces.add(i + 1);
  }
  for (let i = 0; i < tokens.length; i++) {
    if (splitSpaces.has(i)) continue;
    const { start, end, raw } = tokens[i];
    const before = start > 0 ? text[start - 1] : '';
    if (/[A-Za-z0-9_.@~\\/:-]/.test(before) || overlaps(urls, start, end) || overlaps(attrRanges, start, end)) continue;
    if (found.some((c) => start < c.end && end > c.start)) continue;
    pushCandidate(found, text, start, end, raw);
  }

  found.sort((a, b) => a.start - b.start || b.end - a.end);
  const out = [];
  for (const candidate of found) {
    if (candidate.end <= candidate.start) continue;
    if (out.length && candidate.start < out[out.length - 1].end) continue;
    out.push(candidate);
  }
  return out;
}

export function parseInlineFileRef(raw) {
  const value = String(raw || '').trim();
  if (!value || /[\r\n\0]/.test(value) || /^(?:https?|file):\/\//i.test(value)) return null;
  const { path, line } = splitLine(value);
  if (!looksLikePath(path)) return null;
  const space = path.search(/\s/);
  if (space >= 0) {
    const before = path.slice(0, space);
    const explicit = /^(?:[A-Za-z]:[\\/]|\.\.?[\\/]|[\\/]|~[\\/])/.test(path);
    const slash = /[\\/]/.test(before);
    if (!explicit && !slash) return null;
  }
  return { path, line, label: value };
}
