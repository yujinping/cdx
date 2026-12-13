// md2x iframe 冒烟：真实 Chrome + CDP。
// 用法：先 `cdx start`（URL 带 debug=1），再
//   APP_URL="http://127.0.0.1:5399/?token=...&debug=1" node docs/superpowers/smoke/md2x-iframe-smoke.mjs
// 降级路径：cdx 用 MD2X_BIN=/nonexistent/md2x 启动，再加 MODE=fallback。
// 依赖：本机 Google Chrome、Node 22+（内置 WebSocket）。DOC_PATH 指向要预览的 .md（默认 /tmp/cdx-smoke.TaTEHe/readme.md），
// 该文档里必须有一个指向同工作区 docs/other.md 的链接（LINK_SUFFIX 可改）。

import { spawn } from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';

const CHROME = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const PORT = 9411;
const APP = process.env.APP_URL;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitFor(fn, timeout = 15000, label = 'condition') {
  const start = Date.now();
  for (;;) {
    const v = await Promise.resolve().then(fn).catch(() => null);
    if (v) return v;
    if (Date.now() - start > timeout) throw new Error('timeout waiting: ' + label);
    await sleep(150);
  }
}

const userDir = await fs.mkdtemp(path.join(os.tmpdir(), 'cdx-chrome-'));
const chrome = spawn(CHROME, ['--headless=new', `--remote-debugging-port=${PORT}`, `--user-data-dir=${userDir}`,
  '--no-first-run', '--no-default-browser-check', '--disable-gpu', 'about:blank'], { stdio: 'ignore' });

await waitFor(async () => (await fetch(`http://127.0.0.1:${PORT}/json/version`)).ok, 15000, 'chrome devtools');
const target = await (await fetch(`http://127.0.0.1:${PORT}/json/new?about:blank`, { method: 'PUT' })).json();
const ws = new WebSocket(target.webSocketDebuggerUrl);
await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });

let nextId = 1;
const pending = new Map();
const frameSessions = [];
const consoleErrors = [];
ws.onmessage = (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.id && pending.has(msg.id)) {
    const { res, rej } = pending.get(msg.id);
    pending.delete(msg.id);
    msg.error ? rej(new Error(JSON.stringify(msg.error))) : res(msg.result);
    return;
  }
  if (msg.method === 'Target.attachedToTarget' && msg.params.targetInfo.type === 'iframe') {
    frameSessions.push({ sessionId: msg.params.sessionId, targetId: msg.params.targetInfo.targetId });
  }
  if (msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error') {
    consoleErrors.push(msg.params.args.map((a) => a.value ?? a.description).join(' '));
  }
  if (msg.method === 'Log.entryAdded' && msg.params.entry.level === 'error') {
    consoleErrors.push(msg.params.entry.text);
  }
};
function send(method, params = {}, sessionId) {
  const id = nextId++;
  ws.send(JSON.stringify({ id, method, params, ...(sessionId ? { sessionId } : {}) }));
  return new Promise((res, rej) => pending.set(id, { res, rej }));
}
async function evalIn(expression, sessionId) {
  const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true }, sessionId);
  if (r.exceptionDetails) throw new Error('eval failed: ' + JSON.stringify(r.exceptionDetails));
  return r.result.value;
}

const results = [];
function check(name, ok, detail = '') {
  results.push({ name, ok });
  console.log(`${ok ? 'PASS' : 'FAIL'} ${name}${detail ? ' — ' + detail : ''}`);
}

try {
  await send('Runtime.enable');
  await send('Page.enable');
  await send('Log.enable');
  await send('Target.setAutoAttach', { autoAttach: true, waitForDebuggerOnStart: false, flatten: true });
  await send('Page.navigate', { url: APP });
  await waitFor(() => evalIn(`!!(window.__cdxDebug && document.querySelector('#boot.done'))`), 20000, 'app boot');
  check('cdx 启动并暴露调试入口', true);

  const doc = process.env.DOC_PATH || '/tmp/cdx-smoke.TaTEHe/readme.md';
  const linkSuffix = process.env.LINK_SUFFIX || '/docs/other.md';
  await evalIn(`__cdxDebug.openFileViewTab(${JSON.stringify(doc)})`);

  if (process.env.MODE === 'fallback') {
    const fb = await waitFor(() => evalIn(`!!document.querySelector('#fp-view-body .fp-file-md')`), 10000, 'fallback render');
    check('md2x 不可用时显示基础渲染', fb === true);
    await sleep(2500);
    const still = await evalIn(`JSON.stringify({ iframe: !!document.querySelector('iframe.fp-md2x-frame'), md: !!document.querySelector('#fp-view-body .fp-file-md'), toast: document.querySelector('#toast')?.classList.contains('show') })`);
    check('无 iframe、无错误提示', JSON.parse(still).iframe === false && JSON.parse(still).md === true && JSON.parse(still).toast === false, still);
    check('无控制台错误', consoleErrors.length === 0, consoleErrors.slice(0, 3).join(' | '));
    throw Object.assign(new Error('__done__'), { done: true });
  }

  const info = await waitFor(() => evalIn(`(() => {
    const f = document.querySelector('iframe.fp-md2x-frame');
    if (!f || f.dataset.bridge !== '1' || !f.style.height) return null;
    return { bridge: f.dataset.bridge, height: f.style.height, sandbox: f.getAttribute('sandbox') };
  })()`), 20000, 'iframe ready');
  check('iframe + md2x:ready', info.bridge === '1', JSON.stringify(info));
  check('sandbox 无 allow-same-origin', !info.sandbox.includes('allow-same-origin'), info.sandbox);
  check('bridge 撑高 iframe', parseInt(info.height, 10) > 100, info.height);

  // 同一 tab 可能因二次渲染换掉 iframe：按「当前 iframe 的 src」重新绑定 target。
  await sleep(1000);
  const curSrc = await evalIn(`document.querySelector('iframe.fp-md2x-frame')?.src || ''`);
  const curTarget = (await send('Target.getTargets')).targetInfos.find((t) => t.type === 'iframe' && t.url === curSrc);
  const sess = await waitFor(() => frameSessions.find((f) => f.targetId === curTarget?.targetId)?.sessionId, 10000, 'iframe session');
  await send('Runtime.enable', {}, sess);
  const previewReqs = await evalIn(`performance.getEntriesByType('resource').filter((e) => e.name.includes('/api/md2x/preview')).length`);
  check('预览请求不重复渲染（<=2，含预检）', previewReqs <= 2, String(previewReqs));
  const inFrame = (expr) => evalIn(expr, sess);

  check('iframe 初始主题 dark', (await inFrame(`document.documentElement.dataset.theme`)) === 'dark');

  await evalIn(`__cdxDebug.applyTheme('light')`);
  await sleep(700);
  check('主题消息切到 light（未重渲染）', (await inFrame(`document.documentElement.dataset.theme`)) === 'light');

  const click = await inFrame(`(() => {
    const a = document.querySelector('[data-md2x-href]');
    const ev = new MouseEvent('click', { bubbles: true, cancelable: true });
    a.dispatchEvent(ev);
    return JSON.stringify({ prevented: ev.defaultPrevented, href: a.getAttribute('data-md2x-href') });
  })()`);
  check('bridge 拦截点击并 preventDefault', JSON.parse(click).prevented === true, click);

  const suffix = JSON.stringify(linkSuffix);
  const opened = await waitFor(() => evalIn(`__cdxDebug.fp.tabs.some((t) => String(t.path).endsWith(${suffix}))`), 8000, 'tab opened');
  check('链接切到 cdx 内新 tab（source 校验通过）', opened === true);
  const stayed = await waitFor(() => evalIn(`(document.querySelector('iframe.fp-md2x-frame')?.src || '').includes('/api/md2x/preview')`), 8000, 'iframe stays on preview url');
  check('iframe 未跳离（切 tab 后仍是预览 URL）', stayed === true);

  check('无控制台 / CSP 错误', consoleErrors.length === 0, consoleErrors.slice(0, 3).join(' | '));
} catch (err) {
  if (!err.done) check('smoke 执行', false, err.message);
} finally {
  try { ws.close(); } catch { /* ignore */ }
  chrome.kill('SIGKILL');
}

const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} passed`);
process.exit(failed.length ? 1 : 0);
