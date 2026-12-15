/* Safe raw-HTML support for Markdown file previews. Chat Markdown continues to
 * use md.js directly; functions here only build fixed tags from an allowlist.
 */

import { escapeHtml, renderMarkdown } from './md.js';

const IMAGE_EXTS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico', 'bmp', 'avif']);
const ALLOWED_TAGS = new Set([
  'a', 'b', 'blockquote', 'br', 'code', 'del', 'div', 'em', 'figcaption', 'figure',
  'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'hr', 'i', 'img', 'li', 'ol', 'p', 'pre',
  's', 'small', 'span', 'strong', 'sub', 'sup', 'table', 'tbody', 'td', 'tfoot',
  'th', 'thead', 'tr', 'u', 'ul',
]);
const VOID_TAGS = new Set(['br', 'hr', 'img']);
const HTML_VOID_TAGS = new Set([
  'area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input', 'link', 'meta',
  'param', 'source', 'track', 'wbr',
]);
const BLOCK_TAGS = new Set([
  'blockquote', 'div', 'figcaption', 'figure', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
  'hr', 'li', 'ol', 'p', 'pre', 'table', 'tbody', 'td', 'tfoot', 'th', 'thead',
  'tr', 'ul',
]);
const WS = /\s/;
const SAFE_HTML_SOURCE = new RegExp(`</?(?:${[...ALLOWED_TAGS].join('|')})(?=\\s|/?>)`, 'i');

function attrValue(value) {
  return String(value ?? '').replace(/&(?:#\d+|#x[0-9a-f]+|[a-z][a-z0-9]+);/gi, (entity) => {
    const named = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" };
    if (entity === '&amp;') return '&';
    if (entity === '&lt;') return '<';
    if (entity === '&gt;') return '>';
    if (entity === '&quot;') return '"';
    if (entity === '&#39;') return "'";
    const m = entity.match(/^&(?:#(\d+)|#x([0-9a-f]+)|([a-z]+));$/i);
    if (!m) return entity;
    if (m[3]) return named[m[3].toLowerCase()] ?? entity;
    const code = m[1] ? Number(m[1]) : parseInt(m[2], 16);
    if (!Number.isFinite(code) || code < 0 || code > 0x10ffff) return entity;
    try { return String.fromCodePoint(code); } catch { return entity; }
  });
}

function normPath(value) {
  const parts = [];
  for (const seg of String(value || '').replace(/\\/g, '/').split('/')) {
    if (!seg || seg === '.') continue;
    if (seg === '..') { parts.pop(); continue; }
    parts.push(seg);
  }
  return '/' + parts.join('/');
}

function pathInside(path, root) {
  const r = normPath(root);
  const p = normPath(path);
  return r === '/' || p === r || p.startsWith(r + '/');
}

export function previewImagePath(src, { fromPath, roots = [] } = {}) {
  let raw = String(src || '').trim();
  if (!raw || raw.includes('?') || raw.includes('#') || raw.startsWith('//')) return null;
  if (/^[a-z][a-z0-9+.-]*:/i.test(raw)) return null;
  try { raw = decodeURI(raw); } catch { /* keep the literal path */ }
  if (!raw || raw.includes('\0')) return null;
  if (/^[a-z][a-z0-9+.-]*:/i.test(raw) || raw.startsWith('//')) return null;
  const from = String(fromPath || '').replace(/\\/g, '/');
  const base = from.slice(0, Math.max(0, from.lastIndexOf('/')));
  const abs = normPath(raw.startsWith('/') ? raw : base + '/' + raw);
  const ext = abs.slice(abs.lastIndexOf('.') + 1).toLowerCase();
  if (!IMAGE_EXTS.has(ext)) return null;
  if (!roots.some((root) => pathInside(abs, root))) return null;
  return abs;
}

function parseAttrs(source, start) {
  const attrs = [];
  let i = start;
  while (i < source.length) {
    while (i < source.length && WS.test(source[i])) i++;
    if (i >= source.length) break;
    if (source[i] === '>') return { attrs, end: i + 1, selfClose: false };
    if (source[i] === '/' && source[i + 1] === '>') return { attrs, end: i + 2, selfClose: true };
    const nameStart = i;
    while (i < source.length && /[^\s=/>]/.test(source[i])) i++;
    if (i === nameStart) return null;
    const name = source.slice(nameStart, i).toLowerCase();
    while (i < source.length && WS.test(source[i])) i++;
    let value = '';
    if (source[i] === '=') {
      i++;
      while (i < source.length && WS.test(source[i])) i++;
      if (source[i] === '"' || source[i] === "'") {
        const quote = source[i++];
        const valueStart = i;
        while (i < source.length && source[i] !== quote) i++;
        if (i >= source.length) return null;
        value = source.slice(valueStart, i++);
      } else {
        const valueStart = i;
        while (i < source.length && !/[\s>]/.test(source[i])) i++;
        value = source.slice(valueStart, i);
      }
    }
    attrs.push({ name, value });
  }
  return null;
}

function readTag(source, start) {
  let i = start + 1;
  let closing = false;
  if (source[i] === '/') { closing = true; i++; }
  if (!/[a-z]/i.test(source[i] || '')) return null;
  const nameStart = i;
  while (i < source.length && /[a-z0-9-]/i.test(source[i])) i++;
  const name = source.slice(nameStart, i).toLowerCase();
  const parsed = parseAttrs(source, i);
  if (!parsed) return null;
  return { name, closing, attrs: parsed.attrs, selfClose: parsed.selfClose, end: parsed.end, raw: source.slice(start, parsed.end) };
}

function findTagEnd(source, start, name) {
  let depth = 1;
  for (let i = start; i < source.length;) {
    const at = source.indexOf('<', i);
    if (at < 0) return { end: source.length, closed: false };
    const tag = readTag(source, at);
    if (!tag) { i = at + 1; continue; }
    if (tag.name === name) {
      if (tag.closing) depth--;
      else if (!tag.selfClose) depth++;
      if (depth === 0) return { end: tag.end, closed: true };
    }
    i = tag.end;
  }
  return { end: source.length, closed: false };
}

function findDisallowedElementEnd(source, start) {
  const opening = readTag(source, start);
  if (!opening) return { end: source.length, closed: true };
  if (opening.closing || opening.selfClose || HTML_VOID_TAGS.has(opening.name)) {
    return { end: opening.end, closed: true };
  }
  return findTagEnd(source, opening.end, opening.name);
}

function opaqueEnd(source, start) {
  let terminator;
  let contentStart;
  if (source.startsWith('<!--', start)) {
    terminator = '-->';
    contentStart = start + 4;
  } else if (source.startsWith('<![CDATA[', start)) {
    terminator = ']]>';
    contentStart = start + 9;
  } else if (source.startsWith('<?', start)) {
    terminator = '?>';
    contentStart = start + 2;
  } else if (source.startsWith('<!', start)) {
    terminator = '>';
    contentStart = start + 2;
  } else {
    return null;
  }
  const found = source.indexOf(terminator, contentStart);
  return {
    end: found < 0 ? source.length : found + terminator.length,
    closed: found >= 0,
    terminator,
  };
}

function safeUrl(value, schemes) {
  const raw = attrValue(value).trim();
  if (!raw || raw.startsWith('//')) return '';
  if (schemes.includes('http') && /^(?:https?:|mailto:)/i.test(raw)) return raw;
  return '';
}

function dimension(value) {
  const raw = attrValue(value).trim();
  return /^[1-9]\d{0,4}(?:px|%)?$/i.test(raw) ? raw : '';
}

function positiveInt(value) {
  const raw = attrValue(value).trim();
  return /^[1-9]\d{0,3}$/.test(raw) ? raw : '';
}

function tagHtml(tag, options) {
  if (!ALLOWED_TAGS.has(tag.name)) return null;
  if (tag.closing) return VOID_TAGS.has(tag.name) ? '' : `</${tag.name}>`;
  const attrs = new Map();
  for (const attr of tag.attrs) {
    if (!attrs.has(attr.name)) attrs.set(attr.name, attr.value);
  }
  const out = [];
  const add = (name, value) => { if (value !== '') out.push(`${name}="${escapeHtml(value)}"`); };
  if (tag.name === 'img') {
    const path = previewImagePath(attrs.get('src'), options);
    if (!path) {
      const alt = attrValue(attrs.get('alt') || '').trim();
      return alt ? `<span class="raw-img-alt">${escapeHtml(alt)}</span>` : '';
    }
    add('src', options.imageURL(path));
    add('alt', attrValue(attrs.get('alt') || ''));
    add('title', attrValue(attrs.get('title') || ''));
    add('width', dimension(attrs.get('width')));
    add('height', dimension(attrs.get('height')));
  } else if (tag.name === 'a') {
    add('href', safeUrl(attrs.get('href'), ['http']));
    add('title', attrValue(attrs.get('title') || ''));
    if (out.length) out.push('target="_blank"', 'rel="noopener noreferrer"');
  } else {
    if (['div', 'p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'td', 'th'].includes(tag.name)) {
      const align = attrValue(attrs.get('align') || '').toLowerCase();
      if (['left', 'center', 'right'].includes(align)) add('align', align);
    }
    if (tag.name === 'td' || tag.name === 'th') {
      add('colspan', positiveInt(attrs.get('colspan')));
      add('rowspan', positiveInt(attrs.get('rowspan')));
      add('width', dimension(attrs.get('width')));
    }
  }
  return `<${tag.name}${out.length ? ' ' + out.join(' ') : ''}>`;
}

function splitTokens(source, options, state = null) {
  const tokens = [];
  let text = '';
  const flush = () => { if (text) { tokens.push({ type: 'text', value: text }); text = ''; } };
  let i = 0;
  if (state?.blocked) {
    const closing = findTagEnd(source, 0, state.blocked);
    if (!closing.closed) {
      tokens.push({ type: 'literal', value: source, rejected: true });
      return tokens;
    }
    tokens.push({ type: 'literal', value: source.slice(0, closing.end), rejected: true });
    state.blocked = '';
    i = closing.end;
  }
  if (state?.opaque) {
    const end = source.indexOf(state.opaque, i);
    if (end < 0) {
      tokens.push({ type: 'literal', value: source.slice(i), rejected: true });
      return tokens;
    }
    tokens.push({ type: 'literal', value: source.slice(i, end + state.opaque.length), rejected: true });
    i = end + state.opaque.length;
    state.opaque = '';
  }
  for (; i < source.length;) {
    if (source[i] === '`') {
      let ticks = 1;
      while (source[i + ticks] === '`') ticks++;
      const marker = '`'.repeat(ticks);
      const end = source.indexOf(marker, i + ticks);
      if (end >= 0) {
        flush();
        tokens.push({ type: 'code', value: source.slice(i + ticks, end) });
        i = end + ticks;
        continue;
      }
    }
    if (source[i] === '<') {
      const opaque = opaqueEnd(source, i);
      if (opaque) {
        flush();
        tokens.push({ type: 'literal', value: source.slice(i, opaque.end), rejected: true });
        if (!opaque.closed && state) state.opaque = opaque.terminator;
        i = opaque.end;
        continue;
      }
      const tag = readTag(source, i);
      if (tag && ALLOWED_TAGS.has(tag.name)) {
        flush();
        const html = tagHtml(tag, options);
        if (html) tokens.push({ type: 'html', value: html, name: tag.name, closing: tag.closing });
        else if (tag.name === 'img') {
          const alt = tag.attrs.find((a) => a.name === 'alt')?.value;
          if (alt) tokens.push({ type: 'text', value: alt });
        }
        i = tag.end;
        continue;
      }
      if (tag && !tag.closing) {
        flush();
        const result = findDisallowedElementEnd(source, i);
        tokens.push({ type: 'literal', value: source.slice(i, result.end), rejected: true });
        if (!result.closed && state) state.blocked = tag.name;
        i = result.end;
        continue;
      }
    }
    text += source[i++];
  }
  flush();
  return tokens;
}

function renderList(lines, start, options, htmlState) {
  const match = lines[start].match(/^(\s*)([-+*]|\d{1,9}[.)])\s+(.*)$/);
  const baseIndent = match[1].length;
  const ordered = /\d/.test(match[2]);
  const items = [];
  let i = start;
  while (i < lines.length) {
    const item = lines[i].match(/^(\s*)([-+*]|\d{1,9}[.)])\s+(.*)$/);
    if (!item || item[1].length !== baseIndent || (/\d/.test(item[2]) !== ordered)) break;
    const tokens = splitTokens(item[3], options, htmlState);
    items.push(`<li>${tokens.some((token) => token.rejected) ? escapeHtml(item[3]) : inlineTokens(tokens)}</li>`);
    i++;
  }
  const tag = ordered ? 'ol' : 'ul';
  return { html: `<${tag}>${items.join('')}</${tag}>`, next: i };
}

function inlineMd(value) {
  let h = escapeHtml(value);
  h = h.replace(/\[([^\]\n]+)\]\((https?:\/\/[^\s)]+|mailto:[^\s)]+)\)/g,
    (_, label, url) => `<a href="${url}" target="_blank" rel="noopener noreferrer">${label}</a>`);
  h = h.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
  h = h.replace(/__([^_\n]+)__/g, '<strong>$1</strong>');
  h = h.replace(/(^|[^\w*])\*([^*\n]+)\*/g, '$1<em>$2</em>');
  h = h.replace(/~~([^~\n]+)~~/g, '<del>$1</del>');
  h = h.replace(/`([^`\n]+)`/g, (_, code) => `<code>${escapeHtml(code)}</code>`);
  return h;
}

function inlineTokens(tokens) {
  return tokens.map((token) => {
    if (token.type === 'html') return token.value;
    if (token.type === 'literal') return escapeHtml(token.value);
    if (token.type === 'code') return `<code>${escapeHtml(token.value)}</code>`;
    return inlineMd(token.value);
  }).join('');
}

function rawTokens(tokens) {
  return tokens.map((token) => {
    if (token.type === 'html') return token.value;
    if (token.type === 'literal') return escapeHtml(token.value);
    if (token.type === 'code') return escapeHtml('`' + token.value + '`');
    return escapeHtml(token.value);
  }).join('');
}

function lineHasRawBlock(tokens) {
  return tokens.some((token) => token.type === 'html' && BLOCK_TAGS.has(token.name));
}

export function renderMarkdownPreview(source, options = {}) {
  source = String(source ?? '');
  if (!SAFE_HTML_SOURCE.test(source)) return renderMarkdown(source);
  const lines = source.replace(/\r\n?/g, '\n').split('\n');
  const htmlState = { blocked: '' };
  const out = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) { i++; continue; }
    const fence = line.match(/^ {0,3}(`{3,}|~{3,})\s*([^\s`~]*)\s*$/);
    if (fence) {
      const marker = fence[1][0];
      const block = [line];
      i++;
      while (i < lines.length) {
        const close = lines[i].match(/^ {0,3}(`{3,}|~{3,})\s*$/);
        block.push(lines[i]);
        if (close && close[1][0] === marker) { i++; break; }
        i++;
      }
      out.push(renderMarkdown(block.join('\n')));
      continue;
    }

    const tokens = splitTokens(line, options, htmlState);
    if (tokens.some((token) => token.rejected)) {
      out.push(`<p>${escapeHtml(line)}</p>`);
      i++;
      continue;
    }
    if (lineHasRawBlock(tokens)) {
      const opensPre = tokens.some((t) => t.type === 'html' && t.name === 'pre' && !t.closing);
      const closesPre = tokens.some((t) => t.type === 'html' && t.name === 'pre' && t.closing);
      if (opensPre) {
        let html = rawTokens(tokens);
        i++;
        if (!closesPre) {
          const rest = [];
          while (i < lines.length) {
            const next = splitTokens(lines[i], options, htmlState);
            rest.push(next.some((token) => token.rejected) ? escapeHtml(lines[i]) : rawTokens(next));
            i++;
            if (next.some((t) => t.type === 'html' && t.name === 'pre' && t.closing)) break;
          }
          html += '\n' + rest.join('\n');
        }
        out.push(html);
        continue;
      }
      let html = inlineTokens(tokens);
      const opensTable = tokens.some((t) => t.type === 'html' && t.name === 'table' && !t.closing);
      const closesTable = tokens.some((t) => t.type === 'html' && t.name === 'table' && t.closing);
      if (opensTable) {
        html = `<div class="table-wrap">${html}`;
        if (closesTable) {
          html += '</div>';
          i++;
        } else {
          i++;
          const rest = [];
          while (i < lines.length) {
            const next = splitTokens(lines[i], options, htmlState);
            rest.push(next.some((token) => token.rejected) ? escapeHtml(lines[i]) : inlineTokens(next));
            const closes = next.some((t) => t.type === 'html' && t.name === 'table' && t.closing);
            i++;
            if (closes) break;
          }
          html += rest.join('\n') + '</div>';
        }
      } else {
        i++;
      }
      out.push(html);
      continue;
    }

    const heading = line.match(/^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/);
    if (heading && tokens.every((t) => t.type === 'text')) {
      const level = Math.min(6, Math.max(2, heading[1].length + 1));
      out.push(`<h${level}>${inlineMd(heading[2])}</h${level}>`);
      i++;
      continue;
    }
    if (/^ {0,3}([-*_])(?:\s*\1){2,}\s*$/.test(line)) {
      out.push('<hr>');
      i++;
      continue;
    }
    if (/^ {0,3}>/.test(line)) {
      const body = [];
      while (i < lines.length && /^ {0,3}>/.test(lines[i])) {
        body.push(lines[i].replace(/^ {0,3}>\s?/, ''));
        i++;
      }
      out.push(`<blockquote>${renderMarkdownPreview(body.join('\n'), options)}</blockquote>`);
      continue;
    }
    if (/^\s*(?:[-+*]|\d{1,9}[.)])\s+/.test(line)) {
      const rendered = renderList(lines, i, options, htmlState);
      out.push(rendered.html);
      i = rendered.next;
      continue;
    }
    if (line.includes('|') && i + 1 < lines.length && /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(lines[i + 1])) {
      const split = (value) => value.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((x) => x.trim());
      const head = split(line);
      const align = split(lines[i + 1]).map((cell) => {
        const left = cell.startsWith(':');
        const right = cell.endsWith(':');
        return left && right ? 'center' : right ? 'right' : left ? 'left' : '';
      });
      const rows = [];
      i += 2;
      while (i < lines.length && lines[i].includes('|') && lines[i].trim()) {
        const cells = split(lines[i]);
        rows.push(`<tr>${head.map((_, idx) => `<td${align[idx] ? ` style="text-align:${align[idx]}"` : ''}>${inlineMd(cells[idx] || '')}</td>`).join('')}</tr>`);
        i++;
      }
      out.push(`<div class="table-wrap"><table><thead><tr>${head.map((x, idx) => `<th${align[idx] ? ` style="text-align:${align[idx]}"` : ''}>${inlineMd(x)}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table></div>`);
      continue;
    }

    const para = [inlineTokens(tokens)];
    i++;
    while (i < lines.length && lines[i].trim()) {
      const nextTokens = splitTokens(lines[i], options);
      if (nextTokens.some((token) => token.rejected) || lineHasRawBlock(nextTokens) || /^ {0,3}(?:`{3,}|~{3,}|#{1,6}\s+|>|\s*(?:[-+*]|\d{1,9}[.)])\s+)/.test(lines[i])) break;
      para.push(inlineTokens(nextTokens));
      i++;
    }
    out.push(`<p>${para.join('<br>')}</p>`);
  }
  return out.join('\n');
}
