// md2x --embed iframe 的纯函数：URL 拼装、沙箱串、文档内链接解析。
// 不碰 DOM，便于 node --test 直接覆盖（见 md2xframes.test.mjs）。

const DOC_EXTS = new Set(['md', 'markdown', 'mdx', 'dbml']);

export function md2xPreviewURL({ cwd, path, theme, nonce } = {}) {
  const t = theme === 'light' ? 'light' : 'dark';
  const q = new URLSearchParams({ cwd: String(cwd || ''), path: String(path || ''), theme: t });
  if (nonce != null && nonce !== '') q.set('v', String(nonce));
  return '/api/md2x/preview?' + q.toString();
}

// allow-same-origin 永远不能加：md2x 保留 Markdown 原始 HTML，脚本必须跑在
// opaque origin 里。popups 只给 target=_blank 的外链用。
export function md2xSandbox() {
  return 'allow-scripts allow-popups allow-popups-to-escape-sandbox';
}

function normPath(p) {
  const parts = [];
  for (const seg of String(p || '').split('/')) {
    if (seg === '' || seg === '.') continue;
    if (seg === '..') { parts.pop(); continue; }
    parts.push(seg);
  }
  return '/' + parts.join('/');
}

function insideRoot(abs, roots) {
  return (roots || []).some((root) => {
    const r = normPath(root);
    return r === '/' || abs === r || abs.startsWith(r + '/');
  });
}

// 把 iframe 发来的原始 href 解析成工作区内的绝对路径；越界、外链、
// 非文档扩展名一律 null（调用方忽略或提示）。
export function md2xLinkTarget(href, fromPath, roots) {
  let raw = String(href || '').trim();
  if (!raw || raw.startsWith('#')) return null;
  if (/^[a-z][a-z0-9+.-]*:/i.test(raw) || raw.startsWith('//')) return null;
  try { raw = decodeURI(raw); } catch { /* keep raw */ }
  const hashAt = raw.indexOf('#');
  const pathPart = hashAt >= 0 ? raw.slice(0, hashAt) : raw;
  const anchor = hashAt >= 0 ? raw.slice(hashAt + 1) : '';
  if (!pathPart) return null;
  const base = pathPart.slice(pathPart.lastIndexOf('.') + 1).toLowerCase();
  if (!DOC_EXTS.has(base)) return null;
  const from = String(fromPath || '');
  const baseDir = from.slice(0, Math.max(0, from.lastIndexOf('/')));
  const abs = normPath(pathPart.startsWith('/') ? pathPart : baseDir + '/' + pathPart);
  if (!insideRoot(abs, roots)) return null;
  return { absPath: abs, anchor };
}
