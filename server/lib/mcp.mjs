/**
 * Pure helpers for MCP server management (no I/O), so they can be unit tested.
 */

export function validMcpName(name) {
  return typeof name === 'string' && /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/.test(name);
}

/** Split a command line into argv, honouring single/double quotes and backslashes. */
export function splitCommandLine(line) {
  const out = [];
  let cur = '';
  let quote = null;
  let has = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (quote) {
      if (ch === quote) { quote = null; continue; }
      if (ch === '\\' && quote === '"' && i + 1 < line.length) { cur += line[++i]; continue; }
      cur += ch;
      continue;
    }
    if (ch === '"' || ch === "'") { quote = ch; has = true; continue; }
    if (ch === '\\' && i + 1 < line.length) { cur += line[++i]; has = true; continue; }
    if (/\s/.test(ch)) {
      if (has || cur) { out.push(cur); cur = ''; has = false; }
      continue;
    }
    cur += ch;
    has = true;
  }
  if (quote) throw new Error('命令里的引号没有闭合');
  if (has || cur) out.push(cur);
  return out;
}

/**
 * Parse the one-box "target" field: an http(s) URL, or a command line.
 * Returns `{ url }` or `{ command }`.
 */
export function parseMcpTarget(target) {
  const text = String(target || '').trim();
  if (!text) throw new Error('请填写启动命令或 URL');
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(text) && !/^https?:\/\//i.test(text)) {
    throw new Error('只支持 http/https 的 MCP 地址');
  }
  if (/^https?:\/\//i.test(text)) {
    let u;
    try { u = new URL(text); } catch { throw new Error('URL 格式不正确'); }
    if (!/^https?:$/.test(u.protocol)) throw new Error('只支持 http/https 的 MCP 地址');
    return { url: text };
  }
  const command = splitCommandLine(text);
  if (!command.length) throw new Error('请填写启动命令');
  if (command.length > 64) throw new Error('命令参数过多');
  return { command };
}

/** argv for `codex mcp add NAME ...`. */
export function buildMcpAddArgs(name, { url, command, env } = {}) {
  if (!validMcpName(name)) throw new Error('名称只能包含字母、数字、点、短横线和下划线');
  const args = ['mcp', 'add', name];
  if (url) args.push('--url', String(url));
  else if (Array.isArray(command) && command.length) args.push('--', ...command.map(String));
  else throw new Error('缺少 --url 或启动命令');
  for (const [k, v] of Object.entries(env || {})) {
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(k)) throw new Error(`环境变量名不合法：${k}`);
    args.push('--env', `${k}=${v}`);
  }
  return args;
}