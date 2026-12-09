/* Markdown / diff / ANSI rendering for Codex Web.
 * Pure functions only: no DOM access, so they can be unit-tested in Node.
 */

const ESC = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };

export function escapeHtml(value) {
  return String(value ?? '').replace(/[&<>"']/g, (c) => ESC[c]);
}

/** Remove ANSI escape sequences (CSI, OSC, single-char). */
export function stripAnsi(value) {
  return String(value ?? '')
    .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, '')
    .replace(/\x1b[[()#;?]*(?:\d{1,4}(?:;\d{0,4})*)?[0-9A-PR-TZcf-nq-uy=><~]/g, '');
}

const ANSI_FG = {
  30: '#3b4048', 31: '#ff6b6b', 32: '#8bd17c', 33: '#f0b429', 34: '#6aa8ff',
  35: '#c792ea', 36: '#56b6c2', 37: '#d7dae0', 90: '#656c78', 91: '#ff8a8a',
  92: '#a3e08c', 93: '#ffc857', 94: '#8ab8ff', 95: '#d7a6ff', 96: '#7fd6e0', 97: '#ffffff',
};

function styleWrap(text, st) {
  if (!text) return '';
  let out = text;
  if (st.bold) out = `<b>${out}</b>`;
  if (st.dim) out = `<span class="ansi-dim">${out}</span>`;
  if (st.italic) out = `<i>${out}</i>`;
  if (st.underline) out = `<u>${out}</u>`;
  if (st.color) out = `<span style="color:${st.color}">${out}</span>`;
  return out;
}

/** Convert the common SGR colour/bold subset to HTML. Everything is escaped. */
export function ansiToHtml(value) {
  const src = String(value ?? '');
  const re = /\x1b\[([0-9;]*)m/g;
  const st = { bold: false, dim: false, italic: false, underline: false, color: '' };
  let out = '';
  let last = 0;
  let m;
  const push = (text) => { if (text) out += styleWrap(escapeHtml(text), st); };
  while ((m = re.exec(src))) {
    push(src.slice(last, m.index));
    const codes = (m[1] || '0').split(';').map((n) => Number(n || 0));
    for (let i = 0; i < codes.length; i++) {
      const c = codes[i];
      if (c === 0) Object.assign(st, { bold: false, dim: false, italic: false, underline: false, color: '' });
      else if (c === 1) st.bold = true;
      else if (c === 2) st.dim = true;
      else if (c === 3) st.italic = true;
      else if (c === 4) st.underline = true;
      else if (c === 22) { st.bold = false; st.dim = false; }
      else if (c === 23) st.italic = false;
      else if (c === 24) st.underline = false;
      else if (c === 39) st.color = '';
      else if (ANSI_FG[c]) st.color = ANSI_FG[c];
      else if (c === 38 && codes[i + 1] === 5) { st.color = `hsl(${Number(codes[i + 2] || 0) * 360 / 256} 70% 65%)`; i += 2; }
      else if (c === 38 && codes[i + 1] === 2) {
        st.color = `rgb(${Number(codes[i + 2] || 0)},${Number(codes[i + 3] || 0)},${Number(codes[i + 4] || 0)})`;
        i += 4;
      }
    }
    last = re.lastIndex;
  }
  push(src.slice(last));
  return out;
}

function fmtInline(segment) {
  let h = escapeHtml(segment);
  h = h.replace(/\[([^\]\n]+)\]\((https?:\/\/[^\s)]+|mailto:[^\s)]+)\)/g,
    (_, label, url) => `<a href="${url}" target="_blank" rel="noopener noreferrer">${label}</a>`);
  h = h.replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>');
  h = h.replace(/__([^_\n]+)__/g, '<strong>$1</strong>');
  h = h.replace(/(^|[^\w*])\*([^*\n]+)\*/g, '$1<em>$2</em>');
  h = h.replace(/~~([^~\n]+)~~/g, '<del>$1</del>');
  return h;
}

function inline(text) {
  const src = String(text ?? '');
  const out = [];
  let last = 0;
  let m;
  const re = /`([^`\n]+)`/g;
  while ((m = re.exec(src))) {
    out.push(fmtInline(src.slice(last, m.index)));
    out.push(`<code>${escapeHtml(m[1])}</code>`);
    last = re.lastIndex;
  }
  out.push(fmtInline(src.slice(last)));
  return out.join('');
}

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([^\s`~]*)\s*$/;
const HEADING = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const HR = /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/;
const QUOTE = /^ {0,3}>/;
const LIST = /^(\s*)([-+*]|\d{1,9}[.)])\s+(.*)$/;
const TABLE_SEP = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/;

function splitRow(line) {
  return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim());
}

function renderList(lines, start) {
  const first = lines[start].match(LIST);
  const baseIndent = first[1].length;
  const ordered = /\d/.test(first[2]);
  const items = [];
  let i = start;
  while (i < lines.length) {
    const m = lines[i].match(LIST);
    if (!m || m[1].length !== baseIndent) break;
    const content = [m[3]];
    i++;
    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) { i++; break; }
      const nm = line.match(LIST);
      if (nm && nm[1].length === baseIndent) break;
      if (/^\s*/.exec(line)[0].length > baseIndent) { content.push(line.replace(new RegExp(`^\\s{0,${baseIndent + 2}}`), '')); i++; continue; }
      break;
    }
    const joined = content.join('\n');
    const task = joined.match(/^\[([ xX])\]\s+([\s\S]*)$/);
    const body = task
      ? `<label class="task"><input type="checkbox" disabled ${task[1].toLowerCase() === 'x' ? 'checked' : ''}> ${inline(task[2])}</label>`
      : inline(joined).replace(/\n/g, '<br>');
    items.push(`<li>${body}</li>`);
    if (i < lines.length && !lines[i].trim()) {
      let j = i;
      while (j < lines.length && !lines[j].trim()) j++;
      if (j >= lines.length || !lines[j].match(LIST)) break;
      i = j;
    }
  }
  const tag = ordered ? 'ol' : 'ul';
  return { html: `<${tag}>${items.join('')}</${tag}>`, next: i };
}

/**
 * Render a practical Markdown subset. Input is escaped first; only a fixed set of
 * tags is produced, so untrusted model output can never inject HTML.
 */
export function renderMarkdown(src) {
  const lines = String(src ?? '').replace(/\r\n?/g, '\n').split('\n');
  const out = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) { i++; continue; }

    const fence = line.match(FENCE);
    if (fence) {
      const marker = fence[1][0];
      const lang = fence[2] || '';
      const hlLang = lang.trim().split(/\s+/)[0].toLowerCase();
      const code = [];
      i++;
      while (i < lines.length) {
        const close = lines[i].match(FENCE);
        if (close && close[1][0] === marker) { i++; break; }
        code.push(lines[i]);
        i++;
      }
      out.push(`<div class="code-block-inner"><div class="code-head"><span class="code-lang">${escapeHtml(lang || 'text')}</span><button type="button" class="copy-btn" data-copy>复制</button></div><pre class="code"${hlLang ? ` data-hl-lang="${escapeHtml(hlLang)}"` : ''}><code>${escapeHtml(code.join('\n'))}</code></pre></div>`);
      continue;
    }

    const heading = line.match(HEADING);
    if (heading) {
      const level = Math.min(6, Math.max(2, heading[1].length + 1));
      out.push(`<h${level}>${inline(heading[2])}</h${level}>`);
      i++;
      continue;
    }

    if (HR.test(line)) { out.push('<hr>'); i++; continue; }

    if (QUOTE.test(line)) {
      const body = [];
      while (i < lines.length && QUOTE.test(lines[i])) { body.push(lines[i].replace(/^ {0,3}>\s?/, '')); i++; }
      out.push(`<blockquote>${renderMarkdown(body.join('\n'))}</blockquote>`);
      continue;
    }

    if (line.includes('|') && i + 1 < lines.length && TABLE_SEP.test(lines[i + 1])) {
      const head = splitRow(line);
      const align = splitRow(lines[i + 1]).map((c) => {
        const left = c.startsWith(':');
        const right = c.endsWith(':');
        return left && right ? 'center' : right ? 'right' : left ? 'left' : '';
      });
      i += 2;
      const rows = [];
      while (i < lines.length && lines[i].includes('|') && lines[i].trim()) {
        const cells = splitRow(lines[i]);
        rows.push(`<tr>${head.map((_, idx) => `<td${align[idx] ? ` style="text-align:${align[idx]}"` : ''}>${inline(cells[idx] || '')}</td>`).join('')}</tr>`);
        i++;
      }
      out.push(`<div class="table-wrap"><table><thead><tr>${head.map((c, idx) => `<th${align[idx] ? ` style="text-align:${align[idx]}"` : ''}>${inline(c)}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table></div>`);
      continue;
    }

    if (LIST.test(line)) {
      const r = renderList(lines, i);
      out.push(r.html);
      i = r.next;
      continue;
    }

    const para = [line];
    i++;
    while (i < lines.length) {
      const next = lines[i];
      if (!next.trim()) break;
      if (FENCE.test(next) || HEADING.test(next) || HR.test(next) || QUOTE.test(next) || LIST.test(next)) break;
      if (next.includes('|') && i + 1 < lines.length && TABLE_SEP.test(lines[i + 1])) break;
      para.push(next);
      i++;
    }
    out.push(`<p>${inline(para.join('\n')).replace(/\n/g, '<br>')}</p>`);
  }
  return out.join('\n');
}

/** Unified diff with old/new line numbers. */
export function renderDiff(diff) {
  const lines = String(diff ?? '').replace(/\r\n?/g, '\n').split('\n');
  let oldLn = 0;
  let newLn = 0;
  const row = (o, n, sign, text, cls) => `<div class="diff-line ${cls}"><span class="ln">${o}</span><span class="ln">${n}</span><span class="sign">${sign}</span><span class="txt">${escapeHtml(text)}</span></div>`;
  return lines.map((line) => {
    if (line === '') return '';
    if (line.startsWith('@@')) {
      const m = line.match(/@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
      if (m) { oldLn = Number(m[1]); newLn = Number(m[2]); }
      return row('', '', '', line, 'hunk');
    }
    if (line.startsWith('+++') || line.startsWith('---')) return row('', '', '', line, 'meta');
    if (line.startsWith('+')) { const n = newLn++; return row('', n, '+', line.slice(1), 'add'); }
    if (line.startsWith('-')) { const n = oldLn++; return row(n, '', '-', line.slice(1), 'del'); }
    const o = oldLn++;
    const n = newLn++;
    return row(o, n, ' ', line, 'ctx');
  }).join('');
}
