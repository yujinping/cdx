#!/usr/bin/env node
/**
 * codex-web — a local web GUI for the Codex CLI.
 *
 * It spawns `codex app-server` (the CLI's official JSON-RPC/JSONL interface) and
 * bridges it to the browser over HTTP + SSE. No npm dependencies.
 */
import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import crypto from 'node:crypto';
import { spawn, execFile, execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { parseCookies, timingSafeEqualStr, hostAllowed, originAllowed } from './server/lib/security.mjs';
import { validMcpName, parseMcpTarget, buildMcpAddArgs } from './server/lib/mcp.mjs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const PUBLIC_DIR = path.join(__dirname, 'public');
const VERSION = '0.2.5';
const BIND = process.env.CODEX_WEB_HOST || '127.0.0.1';
const PORT_START = Number(process.env.PORT || 4599);
const TOKEN = process.env.CODEX_WEB_TOKEN || crypto.randomBytes(18).toString('hex');
const SESSION_COOKIE = 'codex_web_session';
const OPEN_BROWSER = process.env.CODEX_WEB_NO_OPEN !== '1';
const DEFAULT_CWD = process.env.CODEX_WEB_CWD || os.homedir();
/** Preferred local editor for `file:line` links; first available wins. */
const EDITOR = (() => {
  if (process.env.CODEX_WEB_EDITOR) return process.env.CODEX_WEB_EDITOR;
  for (const bin of ['zed', 'code', 'cursor']) {
    try { execFileSync('which', [bin], { stdio: 'ignore' }); return bin; } catch { /* keep looking */ }
  }
  return '';
})();

const STATE_DIR = process.env.CODEX_WEB_STATE_DIR || path.join(os.homedir(), '.codex-web');

// 会话 Cookie 的密钥落在 ~/.codex-web/session-id，服务重启后浏览器不用重新登录。
function loadSessionId() {
  if (process.env.CODEX_WEB_SESSION) return process.env.CODEX_WEB_SESSION;
  const file = path.join(STATE_DIR, 'session-id');
  try {
    const saved = fs.readFileSync(file, 'utf8').trim();
    if (/^[0-9a-f]{48}$/.test(saved)) return saved;
  } catch { /* ignore */ }
  const id = crypto.randomBytes(24).toString('hex');
  try {
    fs.mkdirSync(STATE_DIR, { recursive: true, mode: 0o700 });
    fs.writeFileSync(file, id + '\n', { mode: 0o600 });
  } catch { /* ignore */ }
  return id;
}
const SESSION_ID = loadSessionId();
const STATE_FILE = path.join(STATE_DIR, 'workspaces.json');
const UPLOAD_DIR = path.join(STATE_DIR, 'uploads');
const AUDIT_FILE = path.join(STATE_DIR, 'audit.jsonl');

let activePort = PORT_START;

const BASE_HEADERS = {
  'Content-Security-Policy':
    "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
    "img-src 'self' data: blob:; connect-src 'self'; font-src 'self'; object-src 'none'; " +
    "base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
  'X-Content-Type-Options': 'nosniff',
  'X-Frame-Options': 'DENY',
  'Referrer-Policy': 'no-referrer',
  'Permissions-Policy': 'camera=(), microphone=(), geolocation=()',
};

// ---------------------------------------------------------------- credentials

function readKeyFromZshrc() {
  try {
    const text = fs.readFileSync(path.join(os.homedir(), '.zshrc'), 'utf8');
    for (const line of text.split('\n')) {
      const m = line.match(/^\s*export\s+CODEX_API_KEY=(.*)$/);
      if (!m) continue;
      let v = m[1].trim().replace(/\s+#.*$/, '');
      if ((v.startsWith('"') && v.endsWith('"')) || (v.startsWith("'") && v.endsWith("'"))) v = v.slice(1, -1);
      if (v && !v.includes('$(')) return v;
    }
  } catch { /* ignore */ }
  return '';
}

// ---------------------------------------------------------------- workspace store

function loadWorkspaceState() {
  try {
    const j = JSON.parse(fs.readFileSync(STATE_FILE, 'utf8'));
    return {
      workspaces: Array.isArray(j.workspaces)
        ? j.workspaces.filter((w) => w && typeof w.path === 'string').map((w) => ({ path: w.path, addedAt: Number(w.addedAt) || 0 }))
        : [],
      hidden: Array.isArray(j.hidden) ? j.hidden.filter((p) => typeof p === 'string') : [],
    };
  } catch {
    return { workspaces: [], hidden: [] };
  }
}

function saveWorkspaceState(st) {
  fs.mkdirSync(STATE_DIR, { recursive: true, mode: 0o700 });
  const payload = JSON.stringify({ version: 2, workspaces: st.workspaces, hidden: st.hidden }, null, 2) + '\n';
  const tmp = `${STATE_FILE}.${process.pid}.${Date.now()}.tmp`;
  fs.writeFileSync(tmp, payload, { mode: 0o600 });
  fs.renameSync(tmp, STATE_FILE);
}

function expandHome(p) {
  const s = String(p || '').trim();
  if (!s) return os.homedir();
  if (s === '~') return os.homedir();
  if (s.startsWith('~/')) return path.join(os.homedir(), s.slice(2));
  return s;
}

/** Prefer the real path so symlinked / trailing-slash spellings don't duplicate. */
function normalizePath(p) {
  const abs = path.resolve(expandHome(p));
  try { return fs.realpathSync.native(abs); } catch { return abs; }
}

function pathExists(p) {
  try { return fs.statSync(p).isDirectory(); } catch { return false; }
}

function workspaceView(st) {
  return {
    workspaces: st.workspaces.map((w) => ({ ...w, exists: pathExists(w.path) })),
    hidden: st.hidden,
  };
}

// ---------------------------------------------------------------- audit

function audit(entry) {
  try {
    fs.mkdirSync(STATE_DIR, { recursive: true, mode: 0o700 });
    const line = JSON.stringify({ ts: new Date().toISOString(), ...entry }) + '\n';
    fs.appendFileSync(AUDIT_FILE, line, { mode: 0o600 });
  } catch (err) {
    console.error('[audit]', err.message);
  }
}

// ---------------------------------------------------------------- app-server child

let child = null;
let childBuf = '';
let childReady = false;
let readyInfo = null;
let initPromise = null;
let shuttingDown = false;
let restartTimer = null;
let restartDelay = 1000;
let nextRpcId = 1;
const pendingRpc = new Map();       // id -> {resolve, reject, timer, method}
const pendingRequests = new Map();  // id -> {method, params, threadId, ts}

function appServerEnv() {
  const env = { ...process.env };
  if (env.CODEX_HOME) {
    try { fs.mkdirSync(env.CODEX_HOME, { recursive: true, mode: 0o700 }); } catch { /* ignore */ }
  }
  env.PATH = ['/usr/local/bin', '/opt/homebrew/bin', '/usr/bin', '/bin', env.PATH || ''].join(':');
  if (!env.CODEX_API_KEY) {
    const k = readKeyFromZshrc();
    if (k) env.CODEX_API_KEY = k;
  }
  return env;
}

function runCodexCli(args, timeoutMs = 45000) {
  return new Promise((resolve, reject) => {
    execFile('codex', args, {
      env: appServerEnv(),
      timeout: timeoutMs,
      maxBuffer: 4 * 1024 * 1024,
    }, (err, stdout, stderr) => {
      if (err) {
        const detail = String(stderr || stdout || err.message || '').trim().slice(0, 2000);
        return reject(new Error(detail || 'codex 命令执行失败'));
      }
      resolve({ stdout: String(stdout || ''), stderr: String(stderr || '') });
    });
  });
}

function threadIdOf(params) {
  if (!params || typeof params !== 'object') return null;
  return params.threadId || params.conversationId || params.thread_id || null;
}

function scheduleRestart() {
  if (shuttingDown || restartTimer) return;
  const delay = restartDelay;
  restartDelay = Math.min(30000, Math.round(restartDelay * 2));
  restartTimer = setTimeout(() => {
    restartTimer = null;
    if (shuttingDown) return;
    console.error(`[codex-web] restarting app-server (delay ${delay}ms)`);
    ensureReady().catch((err) => console.error('[codex-web] restart failed:', err.message));
  }, delay);
  restartTimer.unref?.();
}

function failPending(message) {
  for (const [, p] of pendingRpc) {
    clearTimeout(p.timer);
    p.reject(new Error(message));
  }
  pendingRpc.clear();
  pendingRequests.clear();
}

function spawnChild() {
  if (child) return child;
  const bin = process.env.CODEX_BIN || 'codex';
  const c = spawn(bin, ['app-server'], { env: appServerEnv(), stdio: ['pipe', 'pipe', 'pipe'] });
  child = c;
  childBuf = '';

  c.stdout.setEncoding('utf8');
  c.stdout.on('data', (chunk) => {
    childBuf += chunk;
    if (childBuf.length > 32 * 1024 * 1024) {
      console.error('[codex-web] stdout buffer overflow; restarting app-server');
      try { c.kill('SIGTERM'); } catch { /* ignore */ }
      return;
    }
    let idx;
    while ((idx = childBuf.indexOf('\n')) >= 0) {
      const line = childBuf.slice(0, idx).trim();
      childBuf = childBuf.slice(idx + 1);
      if (line) handleLine(line);
    }
  });

  let errBuf = '';
  c.stderr.setEncoding('utf8');
  c.stderr.on('data', (chunk) => {
    errBuf += chunk;
    const lines = errBuf.split('\n');
    errBuf = lines.pop() ?? '';
    for (const l of lines) {
      if (!l.trim()) continue;
      console.error('[codex]', l);
      broadcast({ type: 'server', event: 'log', line: l });
    }
  });

  c.on('error', (err) => {
    console.error('[codex] spawn error:', err.message);
    if (child === c) child = null;
    childReady = false;
    initPromise = null;
    failPending(`启动 codex 失败: ${err.message}`);
    broadcast({ type: 'server', event: 'error', message: `启动 codex 失败: ${err.message}` });
    scheduleRestart();
  });

  c.on('exit', (code, signal) => {
    console.error(`[codex] app-server exited code=${code} signal=${signal}`);
    if (child === c) child = null;
    childReady = false;
    initPromise = null;
    readyInfo = null;
    failPending('codex app-server 已退出，请重试');
    broadcast({ type: 'server', event: 'exit', code, signal });
    scheduleRestart();
  });

  return c;
}

function writeRpc(obj) {
  const c = spawnChild();
  if (!c.stdin || !c.stdin.writable) throw new Error('codex app-server stdin 不可写');
  c.stdin.write(JSON.stringify(obj) + '\n');
}

function handleLine(line) {
  let msg;
  try {
    msg = JSON.parse(line);
  } catch {
    console.error('[app-server] non-JSON stdout:', line.slice(0, 400));
    return;
  }

  if (msg.method && msg.id !== undefined && msg.id !== null) {
    const params = msg.params || {};
    const entry = { id: msg.id, method: msg.method, params, threadId: threadIdOf(params), ts: Date.now() };
    pendingRequests.set(msg.id, entry);
    broadcast({ type: 'request', ...entry });
    return;
  }

  if (msg.method) {
    const params = msg.params || {};
    broadcast({ type: 'notification', method: msg.method, params, threadId: threadIdOf(params), at: Date.now() });
    return;
  }

  if (msg.id !== undefined && msg.id !== null) {
    const p = pendingRpc.get(msg.id);
    if (!p) return;
    clearTimeout(p.timer);
    pendingRpc.delete(msg.id);
    if (msg.error) p.reject(new Error(msg.error.message || JSON.stringify(msg.error)));
    else p.resolve(msg.result);
  }
}

function rpc(method, params = {}, timeoutMs = 120000) {
  return new Promise((resolve, reject) => {
    const id = nextRpcId++;
    const timer = timeoutMs > 0 ? setTimeout(() => {
      pendingRpc.delete(id);
      reject(new Error(`请求超时: ${method}`));
    }, timeoutMs) : null;
    timer?.unref?.();
    pendingRpc.set(id, { resolve, reject, timer, method });
    try {
      writeRpc({ id, method, params });
    } catch (err) {
      if (timer) clearTimeout(timer);
      pendingRpc.delete(id);
      reject(err);
    }
  });
}

async function ensureReady() {
  if (childReady) return readyInfo;
  if (initPromise) return initPromise;
  initPromise = (async () => {
    spawnChild();
    const info = await rpc('initialize', {
      clientInfo: { name: 'codex-web', title: 'Codex Web', version: VERSION },
      capabilities: { experimentalApi: true, requestAttestation: false },
    }, 30000);
    childReady = true;
    readyInfo = { ...info, version: VERSION };
    restartDelay = 1000;
    broadcast({ type: 'server', event: 'ready', info: readyInfo });
    console.log('[codex-web] app-server ready:', info?.userAgent || '');
    return readyInfo;
  })().catch((err) => {
    initPromise = null;
    childReady = false;
    try { child?.kill('SIGTERM'); } catch { /* ignore */ }
    child = null;
    throw err;
  });
  return initPromise;
}

// ---------------------------------------------------------------- SSE hub

const sseClients = new Map(); // res -> {since}

function broadcast(obj) {
  if (!sseClients.size) return;
  const payload = `data: ${JSON.stringify(obj)}\n\n`;
  for (const res of [...sseClients.keys()]) {
    if (res.writableLength > 8 * 1024 * 1024) {
      // A slow client must not grow the server's memory forever. It will
      // reconnect (EventSource retries) and resync from /api/pending + thread/read.
      try { res.destroy(); } catch { /* ignore */ }
      sseClients.delete(res);
      continue;
    }
    try { res.write(payload); } catch { sseClients.delete(res); }
  }
}

setInterval(() => {
  for (const res of [...sseClients.keys()]) {
    try { res.write(': ping\n\n'); } catch { sseClients.delete(res); }
  }
}, 15000).unref();

// ---------------------------------------------------------------- HTTP helpers

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  '.ico': 'image/x-icon',
  '.json': 'application/json; charset=utf-8',
  '.map': 'application/json; charset=utf-8',
};

function sendJson(res, status, obj) {
  const body = JSON.stringify(obj);
  res.writeHead(status, {
    ...BASE_HEADERS,
    'Content-Type': 'application/json; charset=utf-8',
    'Cache-Control': 'no-store',
  });
  res.end(body);
}

function sendText(res, status, text, type = 'text/plain; charset=utf-8') {
  res.writeHead(status, { ...BASE_HEADERS, 'Content-Type': type, 'Cache-Control': 'no-store' });
  res.end(text);
}

function readRaw(req, limit) {
  return new Promise((resolve, reject) => {
    let size = 0;
    const chunks = [];
    req.on('data', (c) => {
      size += c.length;
      if (size > limit) {
        reject(Object.assign(new Error('请求体过大'), { status: 413 }));
        req.destroy();
        return;
      }
      chunks.push(c);
    });
    req.on('end', () => resolve(Buffer.concat(chunks)));
    req.on('error', reject);
  });
}

async function readJson(req, limit = 2 * 1024 * 1024) {
  const type = String(req.headers['content-type'] || '').toLowerCase();
  if (!type.includes('application/json')) {
    throw Object.assign(new Error('Content-Type 必须是 application/json'), { status: 415 });
  }
  const raw = (await readRaw(req, limit)).toString('utf8');
  if (!raw) return {};
  try { return JSON.parse(raw); } catch { throw Object.assign(new Error('请求体不是合法 JSON'), { status: 400 }); }
}

function isAuthed(req) {
  const cookie = parseCookies(req.headers.cookie)[SESSION_COOKIE];
  if (cookie && timingSafeEqualStr(cookie, SESSION_ID)) return true;
  return timingSafeEqualStr(req.headers['x-auth-token'], TOKEN);
}

function sessionCookie() {
  return `${SESSION_COOKIE}=${SESSION_ID}; Path=/; HttpOnly; SameSite=Lax; Max-Age=604800`;
}

function pickerEntry(d, base) {
  return { name: d.name, path: path.join(base, d.name), hidden: d.name.startsWith('.') };
}

function listDirs(rawPath) {
  const p = normalizePath(rawPath || os.homedir());
  const st = fs.statSync(p);
  if (!st.isDirectory()) throw new Error('不是一个目录');
  const entries = fs.readdirSync(p, { withFileTypes: true })
    .filter((d) => {
      if (d.isDirectory()) return true;
      if (d.isSymbolicLink()) { try { return fs.statSync(path.join(p, d.name)).isDirectory(); } catch { return false; } }
      return false;
    })
    .map((d) => pickerEntry(d, p))
    .sort((a, b) => {
      if (a.hidden !== b.hidden) return a.hidden ? 1 : -1;
      return a.name.localeCompare(b.name, 'zh-Hans-CN');
    })
    .slice(0, 500);
  return { path: p, parent: path.dirname(p), dirs: entries, home: os.homedir(), root: path.parse(p).root };
}

const SKIP_DIRS = new Set(['node_modules', 'dist', 'build', 'target', 'vendor', 'coverage', '.git', '.cache', '.next', '.venv', '__pycache__']);

function walkFiles(root, dir, depth, out, started) {
  // 同步遍历会阻塞事件循环：深度、条数、耗时三重封顶
  if (out.length >= 600 || depth > 4 || Date.now() - started > 400) return;
  let entries;
  try { entries = fs.readdirSync(dir, { withFileTypes: true }); } catch { return; }
  for (const e of entries) {
    if (out.length >= 600) return;
    if (e.name.startsWith('.') || SKIP_DIRS.has(e.name)) continue;
    const p = path.join(dir, e.name);
    if (e.isDirectory()) { walkFiles(root, p, depth + 1, out, started); continue; }
    if (e.isFile() || e.isSymbolicLink()) out.push(path.relative(root, p));
  }
}

// 用于输入框的 @文件补全：优先 git 索引（快、口径统一），否则有限深度遍历。
function listFiles(rawCwd, rawQuery) {
  const root = normalizePath(rawCwd || DEFAULT_CWD);
  if (!pathExists(root)) throw new Error('目录不存在');
  if (!fs.statSync(root).isDirectory()) throw new Error('不是目录');
  const q = String(rawQuery || '').toLowerCase();
  const all = [];
  try {
    const res = execFileSync('git', ['-C', root, 'ls-files', '--cached', '--others', '--exclude-standard'], {
      encoding: 'utf8', timeout: 1500, maxBuffer: 4 * 1024 * 1024, stdio: ['ignore', 'pipe', 'ignore'],
    });
    for (const line of res.split('\n')) { if (line.trim()) all.push(line.trim()); if (all.length >= 4000) break; }
  } catch { /* 不是 git 仓库或 git 缺失 → 走遍历 */ }
  if (!all.length) walkFiles(root, root, 0, all, Date.now());
  const hits = [];
  for (const rel of all) {
    if (hits.length >= 50) break;
    if (/\s/.test(rel)) continue; // 含空格的路径插进 @ 提及会断开，先不列
    if (!q || rel.toLowerCase().includes(q)) hits.push(rel);
  }
  hits.sort((a, b) => a.split('/').length - b.split('/').length || a.length - b.length || a.localeCompare(b));
  return { cwd: root, files: hits.slice(0, 50), total: all.length };
}

function serveStatic(res, pathname) {
  const rel = pathname === '/' ? '/index.html' : pathname;
  const safe = path.normalize(rel).replace(/^(\.\.[/\\])+/, '');
  const file = path.join(PUBLIC_DIR, safe);
  if (!file.startsWith(PUBLIC_DIR + path.sep)) return sendText(res, 404, 'Not found');
  fs.readFile(file, (err, data) => {
    if (err) return sendText(res, 404, 'Not found');
    res.writeHead(200, {
      ...BASE_HEADERS,
      'Content-Type': MIME[path.extname(file)] || 'application/octet-stream',
      'Cache-Control': 'no-store',
    });
    res.end(data);
  });
}

// ---------------------------------------------------------------- routes

const RPC_ALLOW = new Set([
  'thread/list', 'thread/read', 'thread/resume', 'thread/start', 'thread/fork',
  'thread/name/set', 'thread/archive', 'thread/unarchive', 'thread/delete',
  'thread/compact/start', 'thread/turns/list', 'thread/items/list',
  'turn/start', 'turn/steer', 'turn/interrupt',
  'model/list', 'config/read', 'account/read', 'account/rateLimits/read',
  'modelProvider/list', 'modelProvider/default/set',
  'mcpServerStatus/list', 'config/mcpServer/reload', 'mcpServer/oauth/login',
  'command/exec', 'command/exec/write', 'command/exec/resize', 'command/exec/terminate',
]);

function summarizeDecision(result, error) {
  if (error) return 'error';
  if (!result || typeof result !== 'object') return 'empty';
  if (result.decision !== undefined) return `decision:${JSON.stringify(result.decision)}`;
  if (result.action) return `action:${result.action}`;
  if (result.answers) return 'answered';
  if (result.permissions) return `permissions:${result.scope || 'turn'}`;
  return 'responded';
}

async function handle(req, res) {
  const url = new URL(req.url, `http://${BIND}`);
  const pathname = decodeURIComponent(url.pathname);

  if (!hostAllowed(req.headers.host, activePort)) return sendText(res, 421, 'Misdirected request');

  // A URL carrying the token is accepted only for an HTML document. It seeds an
  // HttpOnly cookie and redirects to the clean URL so the token stays out of
  // history, screenshots and referrers.
  if (url.searchParams.get('token') && timingSafeEqualStr(url.searchParams.get('token'), TOKEN)) {
    const accept = String(req.headers.accept || '');
    const isDocument = (req.method === 'GET' || req.method === 'HEAD')
      && !pathname.startsWith('/api/')
      && (accept.includes('text/html') || accept === '*/*' || pathname === '/' || pathname === '/index.html');
    if (isDocument) {
      const clean = new URL(url);
      clean.searchParams.delete('token');
      res.writeHead(302, {
        ...BASE_HEADERS,
        Location: clean.pathname + (clean.search || ''),
        'Set-Cookie': sessionCookie(),
        'Cache-Control': 'no-store',
      });
      res.end();
      return;
    }
  }

  if ((req.method === 'GET' || req.method === 'HEAD') && !pathname.startsWith('/api/')) {
    return serveStatic(res, pathname);
  }

  if (!pathname.startsWith('/api/')) return sendText(res, 404, 'Not found');
  if (!isAuthed(req)) return sendJson(res, 401, { ok: false, error: { message: 'access token 无效或会话已过期' } });

  if (req.method !== 'GET' && req.method !== 'HEAD') {
    if (!originAllowed(req.headers.origin, activePort)) return sendJson(res, 403, { ok: false, error: { message: 'Origin 不被允许' } });
    if (req.headers['x-codex-web'] !== '1') return sendJson(res, 403, { ok: false, error: { message: '缺少 X-Codex-Web 请求头' } });
  }

  // ---- event stream ----
  if (req.method === 'GET' && pathname === '/api/events') {
    res.writeHead(200, {
      ...BASE_HEADERS,
      'Content-Type': 'text/event-stream; charset=utf-8',
      'Cache-Control': 'no-cache, no-transform',
      Connection: 'keep-alive',
      'X-Accel-Buffering': 'no',
    });
    res.write('retry: 2000\n\n');
    res.write(`data: ${JSON.stringify({
      type: 'hello',
      version: VERSION,
      pending: [...pendingRequests.values()],
    })}\n\n`);
    sseClients.set(res, { since: Date.now() });
    const cleanup = () => sseClients.delete(res);
    req.on('close', cleanup);
    res.on('error', cleanup);
    return;
  }

  // ---- bootstrap ----
  if (req.method === 'GET' && pathname === '/api/bootstrap') {
    let info;
    try {
      info = await ensureReady();
    } catch (err) {
      return sendJson(res, 502, { ok: false, error: { message: `codex app-server 启动失败: ${err.message}` } });
    }
    const [modelsRes, cfgRes, acctRes, rateRes] = await Promise.all([
      rpc('model/list', {}, 20000).catch(() => null),
      rpc('config/read', {}, 20000).catch(() => null),
      rpc('account/read', {}, 20000).catch(() => null),
      rpc('account/rateLimits/read', {}, 20000).catch(() => null),
    ]);
    const models = (modelsRes?.data || [])
      .filter((m) => !m.hidden)
      .map((m) => ({
        value: m.model || m.id,
        label: m.displayName || m.model || m.id,
        description: m.description || '',
        isDefault: Boolean(m.isDefault),
        defaultEffort: m.defaultReasoningEffort || '',
        efforts: (m.supportedReasoningEfforts || []).map((e) => e.reasoningEffort).filter(Boolean),
      }));
    const cfg = cfgRes?.config || cfgRes || {};
    const account = acctRes?.account || null;
    return sendJson(res, 200, {
      ok: true,
      version: VERSION,
      node: process.version,
      platform: `${os.platform()} ${os.arch()}`,
      home: os.homedir(),
      codexHome: info?.codexHome || process.env.CODEX_HOME || path.join(os.homedir(), '.codex'),
      cwd: DEFAULT_CWD,
      keyPresent: Boolean(process.env.CODEX_API_KEY || readKeyFromZshrc()),
      account,
      requiresOpenaiAuth: acctRes?.requiresOpenaiAuth ?? null,
      models,
      defaultModel: typeof cfg.model === 'string' ? cfg.model : '',
      provider: typeof cfg.model_provider === 'string' ? cfg.model_provider : '',
      rateLimits: rateRes?.rateLimits || null,
      workspaces: workspaceView(loadWorkspaceState()),
      pending: [...pendingRequests.values()],
      uploads: true,
    });
  }

  if (req.method === 'GET' && pathname === '/api/health') {
    return sendJson(res, 200, {
      ok: true,
      version: VERSION,
      appServer: childReady ? 'ready' : child ? 'starting' : 'down',
      pending: pendingRequests.size,
      uptimeSec: Math.round(process.uptime()),
    });
  }

  if (req.method === 'GET' && pathname === '/api/pending') {
    return sendJson(res, 200, { ok: true, pending: [...pendingRequests.values()] });
  }

  // ---- filesystem picker ----
  if (req.method === 'GET' && pathname === '/api/fs') {
    const target = url.searchParams.get('path') || os.homedir();
    try {
      return sendJson(res, 200, { ok: true, ...listDirs(target) });
    } catch (err) {
      return sendJson(res, 200, { ok: false, error: { message: `打不开 ${target}：${err.message}` } });
    }
  }

  // ---- @file completion ----
  if (req.method === 'GET' && pathname === '/api/files') {
    try {
      return sendJson(res, 200, { ok: true, ...listFiles(url.searchParams.get('cwd') || '', url.searchParams.get('q') || '') });
    } catch (err) {
      return sendJson(res, 200, { ok: false, error: { message: err.message } });
    }
  }

  // ---- workspaces ----
  if (req.method === 'GET' && pathname === '/api/workspaces') {
    return sendJson(res, 200, { ok: true, ...workspaceView(loadWorkspaceState()) });
  }

  if (req.method === 'POST' && pathname === '/api/workspaces') {
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const op = String(body.op || '');
    const raw = String(body.path || '');
    if (!raw) return sendJson(res, 400, { ok: false, error: { message: '缺少 path' } });
    const target = normalizePath(raw);
    const st = loadWorkspaceState();
    try {
      if (op === 'add') {
        if (!pathExists(target)) throw new Error('不是一个存在的目录');
        if (!st.workspaces.some((w) => w.path === target)) st.workspaces.push({ path: target, addedAt: Date.now() });
        st.hidden = st.hidden.filter((p) => p !== target);
        saveWorkspaceState(st);
        audit({ kind: 'workspace.add', path: target });
        return sendJson(res, 200, { ok: true, ...workspaceView(st), path: target });
      }
      if (op === 'remove') {
        st.workspaces = st.workspaces.filter((w) => w.path !== target);
        if (!st.hidden.includes(target)) st.hidden.push(target);
        saveWorkspaceState(st);
        audit({ kind: 'workspace.remove', path: target });
        return sendJson(res, 200, { ok: true, ...workspaceView(st), path: target });
      }
      return sendJson(res, 400, { ok: false, error: { message: `未知 op: ${op}` } });
    } catch (err) {
      return sendJson(res, 200, { ok: false, error: { message: `操作失败：${err.message}` } });
    }
  }

  // ---- thread list / management ----
  if (req.method === 'GET' && pathname === '/api/threads') {
    try {
      await ensureReady();
      const limit = Math.min(200, Math.max(1, Number(url.searchParams.get('limit')) || 50));
      const archived = url.searchParams.get('archived');
      const params = {
        limit,
        cursor: url.searchParams.get('cursor') || null,
        searchTerm: url.searchParams.get('search') || null,
        archived: archived === '1' || archived === 'true',
        sortKey: 'updated_at',
        sortDirection: 'desc',
      };
      const result = await rpc('thread/list', params, 30000);
      return sendJson(res, 200, {
        ok: true,
        data: result?.data || [],
        nextCursor: result?.nextCursor || null,
        backwardsCursor: result?.backwardsCursor || null,
        readStates: result?.readStates || {},
      });
    } catch (err) {
      return sendJson(res, 200, { ok: false, error: { message: err.message } });
    }
  }

  if (req.method === 'POST' && pathname.startsWith('/api/threads/')) {
    const action = pathname.slice('/api/threads/'.length);
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const threadId = String(body.threadId || '');
    if (!threadId) return sendJson(res, 400, { ok: false, error: { message: '缺少 threadId' } });
    try {
      await ensureReady();
      let result;
      if (action === 'rename') {
        const name = String(body.name || '').trim();
        if (!name) return sendJson(res, 400, { ok: false, error: { message: '名称不能为空' } });
        result = await rpc('thread/name/set', { threadId, name }, 20000);
        audit({ kind: 'thread.rename', threadId, name });
      } else if (action === 'archive') {
        const archived = Boolean(body.archived);
        result = await rpc(archived ? 'thread/archive' : 'thread/unarchive', { threadId }, 20000);
        audit({ kind: archived ? 'thread.archive' : 'thread.unarchive', threadId });
      } else if (action === 'delete') {
        result = await rpc('thread/delete', { threadId }, 30000);
        audit({ kind: 'thread.delete', threadId });
      } else if (action === 'fork') {
        result = await rpc('thread/fork', { threadId, lastTurnId: body.lastTurnId || null }, 60000);
        audit({ kind: 'thread.fork', threadId, newThreadId: result?.thread?.id });
      } else if (action === 'compact') {
        result = await rpc('thread/compact/start', { threadId }, 60000);
        audit({ kind: 'thread.compact', threadId });
      } else {
        return sendJson(res, 404, { ok: false, error: { message: `未知操作: ${action}` } });
      }
      return sendJson(res, 200, { ok: true, result });
    } catch (err) {
      return sendJson(res, 200, { ok: false, error: { message: err.message } });
    }
  }

  // ---- generic RPC (allowlisted) ----
  if (req.method === 'POST' && pathname === '/api/rpc') {
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const method = typeof body.method === 'string' ? body.method : '';
    if (!method) return sendJson(res, 400, { ok: false, error: { message: '缺少 method' } });
    if (!RPC_ALLOW.has(method)) return sendJson(res, 403, { ok: false, error: { message: `不允许的 method: ${method}` } });
    try {
      await ensureReady();
      const timeout = Math.min(600000, Math.max(5000, Number(body.timeoutMs) || 120000));
      const result = await rpc(method, body.params ?? {}, timeout);
      return sendJson(res, 200, { ok: true, result });
    } catch (err) {
      return sendJson(res, 200, { ok: false, error: { message: err.message, method } });
    }
  }

  // ---- approvals / user input ----
  if (req.method === 'POST' && pathname === '/api/respond') {
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const id = body.id;
    if (id === undefined || id === null) return sendJson(res, 400, { ok: false, error: { message: '缺少 id' } });
    const entry = pendingRequests.get(id);
    if (!entry) return sendJson(res, 409, { ok: false, error: { message: '该请求已处理或已失效' } });
    const reply = {};
    if (body.error) reply.error = body.error;
    else reply.result = body.result ?? {};
    try {
      writeRpc({ id, ...reply });
    } catch (err) {
      return sendJson(res, 500, { ok: false, error: { message: err.message } });
    }
    pendingRequests.delete(id);
    audit({
      kind: 'approval',
      id,
      method: entry.method,
      threadId: entry.threadId,
      decision: summarizeDecision(body.result, body.error),
      command: entry.params?.command || null,
      cwd: entry.params?.cwd || entry.params?.grantRoot || null,
      reason: entry.params?.reason || null,
    });
    broadcast({ type: 'request/resolved', id, threadId: entry.threadId });
    return sendJson(res, 200, { ok: true });
  }

  // ---- MCP servers (add / remove / login via the codex CLI) ----
  if (pathname === '/api/mcp' && (req.method === 'GET' || req.method === 'POST')) {
    if (req.method === 'GET') {
      try {
        const { stdout } = await runCodexCli(['mcp', 'list', '--json']);
        let parsed = [];
        try { parsed = JSON.parse(stdout || '[]'); } catch { /* older CLI */ }
        const servers = Array.isArray(parsed) ? parsed : (parsed.servers || parsed.data || []);
        return sendJson(res, 200, { ok: true, servers });
      } catch (err) {
        return sendJson(res, 500, { ok: false, error: { message: `读取 MCP 配置失败：${err.message}` } });
      }
    }
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const op = String(body.op || '');
    const name = String(body.name || '').trim();
    if (!validMcpName(name)) return sendJson(res, 400, { ok: false, error: { message: '名称只能包含字母、数字、点、短横线和下划线' } });
    let args;
    try {
      if (op === 'add') {
        const target = parseMcpTarget(body.target);
        args = buildMcpAddArgs(name, { ...target, env: body.env });
      } else if (op === 'remove') {
        args = ['mcp', 'remove', name];
      } else if (op === 'login' || op === 'logout') {
        args = ['mcp', op, name];
      } else {
        return sendJson(res, 400, { ok: false, error: { message: `未知操作：${op}` } });
      }
    } catch (err) {
      return sendJson(res, 400, { ok: false, error: { message: err.message } });
    }
    try {
      const { stdout, stderr } = await runCodexCli(args, op === 'login' ? 120000 : 45000);
      audit({ kind: `mcp.${op}`, name });
      rpc('config/mcpServer/reload', {}, 15000).catch(() => {});
      return sendJson(res, 200, { ok: true, output: String(stdout || stderr || '').trim().slice(0, 4000) });
    } catch (err) {
      return sendJson(res, 500, { ok: false, error: { message: err.message } });
    }
  }

  // ---- uploads (used for pasted / dropped images) ----
  if (req.method === 'POST' && pathname === '/api/open') {
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const raw = String(body.path || '').trim();
    if (!raw) return sendJson(res, 400, { ok: false, error: { message: '缺少文件路径' } });
    const cwd = body.cwd ? path.resolve(expandHome(String(body.cwd))) : process.cwd();
    let file = expandHome(raw);
    if (!path.isAbsolute(file)) file = path.resolve(cwd, file);
    let stat;
    try { stat = fs.statSync(file); } catch { return sendJson(res, 404, { ok: false, error: { message: `文件不存在：${raw}` } }); }
    if (!stat.isFile()) return sendJson(res, 400, { ok: false, error: { message: '不是文件' } });
    const line = Math.max(1, Math.min(Number(body.line) || 1, 10_000_000));
    const target = `${file}:${line}`;
    const args = EDITOR === 'zed' ? [target] : EDITOR === 'code' || EDITOR === 'cursor' ? ['-g', target] : [file];
    try {
      if (EDITOR) execFileSync(EDITOR, args, { stdio: 'ignore', timeout: 5000 });
      else execFileSync('open', args, { stdio: 'ignore', timeout: 5000 });
    } catch (err) {
      return sendJson(res, 500, { ok: false, error: { message: `打开编辑器失败：${err.message}` } });
    }
    audit({ kind: 'file.open', path: file, line });
    return sendJson(res, 200, { ok: true, path: file, line, editor: EDITOR || 'default' });
  }

  if (req.method === 'POST' && pathname === '/api/exec') {
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const command = Array.isArray(body.command) ? body.command.map(String).filter(Boolean) : [];
    if (!command.length) return sendJson(res, 400, { ok: false, error: { message: '缺少命令' } });
    const processId = String(body.processId || '') || `exec-${crypto.randomBytes(6).toString('hex')}`;
    const cwd = body.cwd ? path.resolve(expandHome(String(body.cwd))) : process.cwd();
    const cols = Math.max(20, Math.min(Number(body.cols) || 120, 400));
    const rows = Math.max(5, Math.min(Number(body.rows) || 30, 200));
    const params = {
      command, processId, cwd, tty: true, streamStdin: true, streamStdoutStderr: true,
      size: { rows, cols }, disableTimeout: true,
    };
    audit({ kind: 'exec.start', processId, command, cwd });
    // command/exec resolves only when the process exits; do not block the HTTP call.
    rpc('command/exec', params, 0)
      .then(() => broadcast({ type: 'notification', method: 'web/execExited', params: { processId }, at: Date.now() }))
      .catch((err) => broadcast({ type: 'notification', method: 'web/execExited', params: { processId, error: err.message }, at: Date.now() }));
    return sendJson(res, 200, { ok: true, processId });
  }

  if (req.method === 'POST' && pathname === '/api/exec/write') {
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const processId = String(body.processId || '');
    if (!processId) return sendJson(res, 400, { ok: false, error: { message: '缺少 processId' } });
    try {
      await rpc('command/exec/write', { processId, deltaBase64: body.deltaBase64 || null, closeStdin: !!body.closeStdin }, 15000);
      return sendJson(res, 200, { ok: true });
    } catch (err) { return sendJson(res, 500, { ok: false, error: { message: err.message } }); }
  }

  if (req.method === 'POST' && pathname === '/api/exec/terminate') {
    let body;
    try { body = await readJson(req); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    const processId = String(body.processId || '');
    if (!processId) return sendJson(res, 400, { ok: false, error: { message: '缺少 processId' } });
    try {
      await rpc('command/exec/terminate', { processId }, 15000);
      return sendJson(res, 200, { ok: true });
    } catch (err) { return sendJson(res, 500, { ok: false, error: { message: err.message } }); }
  }

  if (req.method === 'POST' && pathname === '/api/upload') {
    const type = String(req.headers['content-type'] || '').split(';')[0].trim().toLowerCase();
    const ext = { 'image/png': 'png', 'image/jpeg': 'jpg', 'image/gif': 'gif', 'image/webp': 'webp' }[type];
    if (!ext) return sendJson(res, 415, { ok: false, error: { message: '只支持 PNG/JPEG/GIF/WebP 图片' } });
    let buf;
    try { buf = await readRaw(req, 20 * 1024 * 1024); } catch (err) { return sendJson(res, err.status || 400, { ok: false, error: { message: err.message } }); }
    if (!buf.length) return sendJson(res, 400, { ok: false, error: { message: '空文件' } });
    try {
      fs.mkdirSync(UPLOAD_DIR, { recursive: true, mode: 0o700 });
      const hash = crypto.createHash('sha256').update(buf).digest('hex');
      const name = `${hash}.${ext}`;
      const file = path.join(UPLOAD_DIR, name);
      if (!fs.existsSync(file)) fs.writeFileSync(file, buf, { mode: 0o600 });
      return sendJson(res, 200, { ok: true, path: file, url: `/api/uploads/${name}`, name });
    } catch (err) {
      return sendJson(res, 500, { ok: false, error: { message: err.message } });
    }
  }

  if (req.method === 'GET' && pathname.startsWith('/api/uploads/')) {
    const name = pathname.slice('/api/uploads/'.length);
    if (!/^[a-f0-9]{64}\.(png|jpg|gif|webp)$/.test(name)) return sendJson(res, 404, { ok: false, error: { message: 'Not found' } });
    const file = path.join(UPLOAD_DIR, name);
    return fs.readFile(file, (err, data) => {
      if (err) return sendJson(res, 404, { ok: false, error: { message: 'Not found' } });
      res.writeHead(200, {
        ...BASE_HEADERS,
        'Content-Type': MIME[path.extname(file)] || 'application/octet-stream',
        'Cache-Control': 'private, max-age=300',
      });
      res.end(data);
    });
  }

  // ---- audit log ----
  if (req.method === 'GET' && pathname === '/api/audit') {
    const limit = Math.min(500, Math.max(1, Number(url.searchParams.get('limit')) || 100));
    try {
      const text = fs.readFileSync(AUDIT_FILE, 'utf8');
      const lines = text.trim().split('\n').filter(Boolean).slice(-limit).map((l) => {
        try { return JSON.parse(l); } catch { return { raw: l }; }
      });
      return sendJson(res, 200, { ok: true, entries: lines });
    } catch {
      return sendJson(res, 200, { ok: true, entries: [] });
    }
  }

  if (req.method === 'POST' && pathname === '/api/shutdown') {
    sendJson(res, 200, { ok: true });
    setTimeout(() => shutdown(0), 50);
    return;
  }

  return sendJson(res, 404, { ok: false, error: { message: 'Not found' } });
}

// ---------------------------------------------------------------- startup

const requestListener = (req, res) => {
  handle(req, res).catch((err) => {
    console.error('[http]', err);
    if (!res.headersSent) sendJson(res, err.status || 500, { ok: false, error: { message: err.message } });
    else res.end();
  });
};

const server = http.createServer(requestListener);
server.requestTimeout = 0;
server.headersTimeout = 60000;

function listen(port, triesLeft = 12) {
  return new Promise((resolve, reject) => {
    const onError = (err) => {
      server.off('listening', onListening);
      if (err.code === 'EADDRINUSE' && triesLeft > 0) {
        console.error(`[codex-web] 端口 ${port} 被占用，尝试 ${port + 1}`);
        resolve(listen(port + 1, triesLeft - 1));
      } else {
        reject(err);
      }
    };
    const onListening = () => {
      server.off('error', onError);
      const actual = server.address()?.port || port;
      activePort = actual;
      resolve(actual);
    };
    server.once('error', onError);
    server.once('listening', onListening);
    server.listen(port, BIND);
  });
}

function shutdown(code = 0) {
  if (shuttingDown) return;
  shuttingDown = true;
  if (restartTimer) clearTimeout(restartTimer);
  for (const res of [...sseClients.keys()]) {
    try { res.end(); } catch { /* ignore */ }
  }
  sseClients.clear();
  try { server.close(); } catch { /* ignore */ }
  if (child) {
    try { child.kill('SIGTERM'); } catch { /* ignore */ }
    setTimeout(() => { try { child?.kill('SIGKILL'); } catch { /* ignore */ } }, 1500).unref();
  }
  setTimeout(() => process.exit(code), 300).unref();
}

process.on('SIGINT', () => shutdown(0));
process.on('SIGTERM', () => shutdown(0));
process.on('uncaughtException', (err) => console.error('[uncaught]', err));
process.on('unhandledRejection', (err) => console.error('[unhandled]', err));

try {
  activePort = await listen(PORT_START);
  const url = `http://${BIND}:${activePort}/?token=${TOKEN}`;
  console.log('');
  console.log(`  Codex Web v${VERSION} 已启动`);
  console.log(`  → ${url}`);
  console.log('');
  console.log('  提示：网址里带访问令牌，不要分享给别人。Ctrl+C 退出。');
  console.log('');
  if (OPEN_BROWSER) {
    const opener = os.platform() === 'darwin' ? ['open', [url]] : os.platform() === 'win32' ? ['cmd', ['/c', 'start', '', url]] : ['xdg-open', [url]];
    try { spawn(opener[0], opener[1], { detached: true, stdio: 'ignore' }).unref(); } catch { /* ignore */ }
  }
} catch (err) {
  console.error('[codex-web] 监听失败:', err.message);
  process.exit(1);
}
