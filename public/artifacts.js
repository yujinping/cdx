/* 回复正文产物链接的纯函数层：路径归一化、turn 产物汇总、预览分类、
 * 候选词生成与文本匹配。不碰 DOM、不发网络请求，Node 单测可直接 import；
 * 浏览器里由 app.js 消费（契约见 docs/superpowers/specs/2026-12-09-reply-artifact-links.md §3/§5）。
 */

import { changeKind } from './changes.js';
import { codeSpecFor } from './filecm.js';

const MAX_PATH = 4096;
/* 候选词前后允许出现的“边界字符”之外才算命中；中文、标点、空白、引号都算边界。 */
const BOUNDARY = /[A-Za-z0-9_./@-]/;

export const IMAGE_EXTS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico', 'bmp', 'avif']);
export const MARKDOWN_EXTS = new Set(['md', 'markdown', 'mdx']);
/* 右栏没有代码高亮、但按纯文本预览是安全的扩展名。ini/conf/env/properties
   已由 codeSpecFor 归入 code，这里的集合只兜底剩余纯文本。 */
export const TEXT_EXTS = new Set([
  'txt', 'text', 'log', 'csv', 'tsv', 'ini', 'conf', 'env', 'properties', 'lock',
]);

/* ------------------------------------------------ 路径工具 */

function baseOf(p) {
  const s = String(p || '').replace(/\\/g, '/');
  const i = s.lastIndexOf('/');
  return i >= 0 ? s.slice(i + 1) : s;
}

function extOf(p) {
  const base = baseOf(p).toLowerCase();
  const dot = base.lastIndexOf('.');
  return dot > 0 ? base.slice(dot + 1) : '';
}

function stripFileScheme(p) {
  if (!/^file:\/\//i.test(p)) return p;
  return p.replace(/^file:\/\//i, '').replace(/^localhost(?=\/)/i, '');
}

function decodeMaybe(p) {
  if (!/%[0-9A-Fa-f]{2}/.test(p)) return p;
  try { return decodeURIComponent(p); } catch { return p; }
}

/* 把已统一成 `/` 的路径拆成 { root, segs }；root 为 '' 表示相对路径。 */
function parsePath(p) {
  let root = '';
  let rest = p;
  const win = /^([A-Za-z]):\/(.*)$/.exec(p);
  if (win) {
    root = win[1].toUpperCase() + ':/';
    rest = win[2];
  } else if (p.startsWith('//')) {
    root = '//';
    rest = p.slice(2);
  } else if (p.startsWith('/')) {
    root = '/';
    rest = p.slice(1);
  }
  return { root, segs: rest ? rest.split('/').filter(Boolean) : [] };
}

/* 词法折叠 `.` / `..`；绝对路径在根处夹紧，相对路径保留开头的 `..`。 */
function foldSegs(segs, absolute) {
  const out = [];
  for (const s of segs) {
    if (!s || s === '.') continue;
    if (s === '..') {
      if (out.length && out[out.length - 1] !== '..') out.pop();
      else if (!absolute) out.push('..');
      continue;
    }
    out.push(s);
  }
  return out;
}

function joinParsed({ root, segs }) {
  const body = segs.join('/');
  if (root) return root + body;
  return body;
}

function sameRoot(a, b) {
  return a.toLowerCase() === b.toLowerCase();
}

function relativeSegs(fromSegs, toSegs) {
  let i = 0;
  while (i < fromSegs.length && i < toSegs.length && fromSegs[i] === toSegs[i]) i++;
  const out = [];
  for (let k = i; k < fromSegs.length; k++) out.push('..');
  for (let k = i; k < toSegs.length; k++) out.push(toSegs[k]);
  return out;
}

function cleanCwd(cwd) {
  if (typeof cwd !== 'string') return null;
  let c = cwd.trim();
  if (!c) return null;
  c = decodeMaybe(stripFileScheme(c)).replace(/\\/g, '/');
  if (/^\/[A-Za-z]:\//.test(c)) c = c.slice(1);
  const parsed = parsePath(c);
  if (!parsed.root) return null;
  return { root: parsed.root, segs: foldSegs(parsed.segs, true) };
}

/* ------------------------------------------------ 契约函数 */

/** 归一化 app-server 的 fileChange / imageGeneration 路径。非法输入返回 null。 */
export function normalizeArtifactPath(raw, cwd) {
  if (typeof raw !== 'string') return null;
  let p = raw.trim();
  if (!p || p.includes('\0') || p.length > MAX_PATH) return null;

  p = decodeMaybe(stripFileScheme(p)).replace(/\\/g, '/');
  if (!p || p.includes('\0') || p.length > MAX_PATH) return null;
  /* file:///C:/x 去掉 scheme 后是 /C:/x，还原成盘符路径。 */
  if (/^\/[A-Za-z]:\//.test(p)) p = p.slice(1);

  const cwdParsed = cleanCwd(cwd);
  const rawParsed = parsePath(p);

  let absParsed;
  if (rawParsed.root) {
    absParsed = { root: rawParsed.root, segs: foldSegs(rawParsed.segs, true) };
  } else if (cwdParsed) {
    absParsed = {
      root: cwdParsed.root,
      segs: foldSegs([...cwdParsed.segs, ...rawParsed.segs], true),
    };
  } else {
    absParsed = { root: '', segs: foldSegs(rawParsed.segs, false) };
  }

  const base = absParsed.segs[absParsed.segs.length - 1] || '';
  if (!base || base === '.' || base === '..') return null;
  const abs = joinParsed(absParsed);

  let rel = abs;
  let outside = true;
  if (cwdParsed && absParsed.root && sameRoot(cwdParsed.root, absParsed.root)) {
    const relSegs = relativeSegs(cwdParsed.segs, absParsed.segs);
    rel = relSegs.length ? relSegs.join('/') : '.';
    outside = relSegs[0] === '..';
  }

  return { abs, rel, base, outside };
}

/** 汇总某个 turn 的新增产物；只认 add，同 turn 后出现的 delete 移除，update 不算。 */
export function collectArtifacts(items, turnId, cwd = '') {
  const map = new Map();
  const list = Array.isArray(items) ? items : [];
  for (const it of list) {
    if (!it || it._turnId !== turnId) continue;
    if (it.type === 'fileChange') {
      const changes = Array.isArray(it.changes) ? it.changes : [];
      for (const change of changes) {
        if (!change) continue;
        const letter = changeKind(change.kind).letter;
        if (letter !== 'A' && letter !== 'D') continue; // update 不加入也不清除
        const norm = normalizeArtifactPath(change.path, cwd);
        if (!norm) continue;
        if (letter === 'A') {
          if (!map.has(norm.abs)) map.set(norm.abs, { ...norm, kind: 'add' });
        } else {
          map.delete(norm.abs);
        }
      }
    } else if (it.type === 'imageGeneration') {
      /* 只把「生成」的图片算新增产物；imageView 是查看已有图片，不是产物。
         app-server 用 savedPath，历史记录可能用 saved_path。 */
      const raw = it.savedPath || it.saved_path || it.path;
      const norm = normalizeArtifactPath(raw, cwd);
      if (norm && !map.has(norm.abs)) map.set(norm.abs, { ...norm, kind: 'add' });
    }
  }
  return [...map.values()];
}

/** 右栏预览分类：image / markdown / code / text / unknown。 */
export function previewKindOf(abs) {
  const ext = extOf(abs);
  if (IMAGE_EXTS.has(ext)) return 'image';
  if (MARKDOWN_EXTS.has(ext)) return 'markdown';
  if (codeSpecFor(String(abs || ''))) return 'code';
  if (TEXT_EXTS.has(ext)) return 'text';
  return 'unknown';
}

/** 生成候选词：绝对路径、rel、./rel、唯一 basename；token 去重、长度降序。 */
export function artifactCandidates(artifacts) {
  const list = Array.isArray(artifacts) ? artifacts.filter(Boolean) : [];
  const baseCount = new Map();
  for (const a of list) {
    if (!a.base) continue;
    baseCount.set(a.base, (baseCount.get(a.base) || 0) + 1);
  }
  const seen = new Set();
  const out = [];
  const push = (token, artifact, kind) => {
    if (!token || seen.has(token)) return;
    seen.add(token);
    out.push({ token, artifact, kind });
  };
  for (const a of list) push(a.abs, a, 'abs');
  for (const a of list) if (!a.outside && a.rel) push(a.rel, a, 'rel');
  for (const a of list) if (!a.outside && a.rel) push('./' + a.rel, a, 'dotrel');
  for (const a of list) if (a.base && baseCount.get(a.base) === 1) push(a.base, a, 'base');
  out.sort((x, y) => y.token.length - x.token.length
    || (x.token < y.token ? -1 : x.token > y.token ? 1 : 0));
  return out;
}

function boundaryOk(text, start, end) {
  const before = start > 0 ? text[start - 1] : '';
  const after = end < text.length ? text[end] : '';
  if (before && BOUNDARY.test(before)) return false;
  if (after && BOUNDARY.test(after)) return false;
  return true;
}

/** 在纯文本里找产物提及；返回按 start 升序、互不重叠的 span，支持 :line。 */
export function findArtifactSpans(text, candidates) {
  if (typeof text !== 'string' || !text) return [];
  const cands = Array.isArray(candidates) ? candidates : [];
  const found = [];

  for (const cand of cands) {
    const token = cand && cand.token;
    if (!token) continue;
    let idx = text.indexOf(token);
    while (idx !== -1) {
      const tokenEnd = idx + token.length;
      let end = tokenEnd;
      let line = null;

      /* 紧跟 :digits 时把行号并进链接文本；数字超过 6 位视为普通文本。 */
      if (text[tokenEnd] === ':') {
        let j = tokenEnd + 1;
        let digits = '';
        while (j < text.length && text[j] >= '0' && text[j] <= '9' && digits.length < 6) {
          digits += text[j];
          j++;
        }
        const moreDigit = text[j] >= '0' && text[j] <= '9';
        if (digits && !moreDigit) {
          line = Number(digits);
          end = j;
        }
      }

      if (line !== null && boundaryOk(text, idx, end)) {
        found.push({ start: idx, end, artifact: cand.artifact, line, token });
      } else if (boundaryOk(text, idx, tokenEnd)) {
        found.push({ start: idx, end: tokenEnd, artifact: cand.artifact, line: null, token });
      }
      idx = text.indexOf(token, idx + 1);
    }
  }

  found.sort((a, b) => a.start - b.start
    || (b.end - b.start) - (a.end - a.start)
    || b.token.length - a.token.length
    || (a.token < b.token ? -1 : a.token > b.token ? 1 : 0));

  const out = [];
  let lastEnd = -1;
  for (const span of found) {
    if (span.start < lastEnd) continue; // 最长优先：重叠的后到的丢弃
    out.push(span);
    lastEnd = span.end;
  }
  return out;
}
