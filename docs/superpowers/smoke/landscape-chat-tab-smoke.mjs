// 手机横屏「对话」Tab 冒烟：真实 Chrome + CDP。
// 用法：先启动一个带新前端的 cdx（例如 CDX_PORT=5399 CDX_STATE_DIR=$(mktemp -d) cdx start），再
//   APP_URL="http://127.0.0.1:5399/?token=..." node docs/superpowers/smoke/landscape-chat-tab-smoke.mjs
// 依赖：本机 Google Chrome、Node 22+（内置 WebSocket）。
// 覆盖：844×390 / 932×430 / 667×375 三档横屏、Tab 切换草稿、转竖屏与再转回、焦点恢复、无横向溢出。

import { spawn } from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';

const CHROME = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const PORT = 9412;
const APP = process.env.APP_URL;
if (!APP) {
  console.error('缺少 APP_URL，例如 APP_URL="http://127.0.0.1:5399/?token=..." node ' + process.argv[1]);
  process.exit(2);
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const userDir = await fs.mkdtemp(path.join(os.tmpdir(), 'cdx-lp-smoke-'));
const chrome = spawn(CHROME, ['--headless=new', `--remote-debugging-port=${PORT}`, `--user-data-dir=${userDir}`,
  '--no-first-run', '--no-default-browser-check', '--disable-gpu', 'about:blank'], { stdio: 'ignore' });

let target;
for (let i = 0; i < 100; i++) {
  try {
    const list = await (await fetch(`http://127.0.0.1:${PORT}/json/list`)).json();
    target = list.find((t) => t.type === 'page');
    if (target) break;
  } catch { /* chrome 还在起 */ }
  await sleep(150);
}
if (!target) throw new Error('Chrome DevTools 未就绪');

const ws = new WebSocket(target.webSocketDebuggerUrl);
await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej; });

let nextId = 1;
const pending = new Map();
const errors = [];
ws.onmessage = (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.id && pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
    return;
  }
  if (msg.method === 'Runtime.exceptionThrown') {
    errors.push(msg.params.exceptionDetails?.exception?.description || 'exception');
  }
  if (msg.method === 'Log.entryAdded' && msg.params.entry.level === 'error') {
    errors.push(msg.params.entry.text);
  }
};
function send(method, params = {}) {
  const id = nextId++;
  ws.send(JSON.stringify({ id, method, params }));
  return new Promise((res, rej) => pending.set(id, (m) => (m.error ? rej(new Error(method + ': ' + JSON.stringify(m.error))) : res(m.result))));
}
async function evalIn(expression) {
  const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  if (r.exceptionDetails) throw new Error('eval failed: ' + JSON.stringify(r.exceptionDetails));
  return r.result.value;
}
async function setViewport(width, height, landscape) {
  await send('Emulation.setDeviceMetricsOverride', {
    width, height, deviceScaleFactor: 2, mobile: true,
    screenOrientation: landscape
      ? { type: 'landscapePrimary', angle: 90 }
      : { type: 'portraitPrimary', angle: 0 },
  });
  await sleep(1000);
}

const results = [];
function check(name, ok, detail = '') {
  results.push({ name, ok });
  console.log(`${ok ? 'PASS' : 'FAIL'} ${name}${detail ? ' — ' + detail : ''}`);
}

const snapshot = () => evalIn(`(() => {
  const rect = (sel) => { const el = document.querySelector(sel); if (!el) return null; const r = el.getBoundingClientRect(); return { w: Math.round(r.width), h: Math.round(r.height) }; };
  const wrap = document.querySelector('#composer-wrap');
  const active = document.querySelector('#fp-tabstrip .fp-tab.active .fp-tab-label');
  return {
    layout: document.documentElement.dataset.layout || '',
    chatTabs: document.querySelectorAll('.fp-tab[data-id="chat"]').length,
    firstTab: document.querySelector('#fp-tabstrip .fp-tab .fp-tab-label')?.textContent.trim() || '',
    activeTab: active?.textContent.trim() || '',
    wrapParent: wrap?.parentElement?.id || '',
    panelHidden: document.querySelector('#filepanel').hidden,
    input: document.querySelector('#input')?.value || '',
    msgs: rect('#messages'),
    inputBox: rect('#input'),
    btnFiles: getComputedStyle(document.querySelector('#btn-files')).display,
    fpClose: getComputedStyle(document.querySelector('#fp-close')).display,
    actions: getComputedStyle(document.querySelector('.fp-actions')).display,
    overflow: document.documentElement.scrollWidth - window.innerWidth,
  };
})()`);

try {
  await send('Page.enable');
  await send('Runtime.enable');
  await send('Log.enable');
  await send('Emulation.setTouchEmulationEnabled', { enabled: true, maxTouchPoints: 5 });
  await setViewport(844, 390, true);
  await send('Page.navigate', { url: APP });
  await sleep(4500);

  let s = await snapshot();
  check('844 横屏进入对话 Tab', s.layout === 'phone-landscape' && s.chatTabs === 1 && s.firstTab === '对话' && s.activeTab === '对话', JSON.stringify(s));
  check('输入区在对话 Tab 内', s.wrapParent === 'fp-pane-chat');
  check('844 消息区 ≥ 300px', s.msgs.h >= 300, s.msgs.h + 'px');
  check('输入框撑满 ≥ 180px', s.inputBox.h >= 180, s.inputBox.h + 'px');
  check('隐藏右栏关闭 / 切换入口', s.btnFiles === 'none' && s.fpClose === 'none');
  check('无横向溢出', s.overflow <= 0, String(s.overflow));

  await evalIn(`(() => { const i = document.querySelector('#input'); i.focus(); i.value = 'draft-keep'; i.dispatchEvent(new Event('input', { bubbles: true })); document.querySelector('.fp-tab[data-id="files"] .fp-tab-label').click(); return true; })()`);
  await sleep(800);
  s = await snapshot();
  check('文件 Tab 隐藏输入区', s.activeTab === '文件' && s.wrapParent === 'fp-pane-chat');
  check('文件 Tab 恢复刷新 / 全屏', s.actions !== 'none', s.actions);
  await evalIn(`document.querySelector('.fp-tab[data-id="chat"] .fp-tab-label').click(); true`);
  await sleep(500);
  s = await snapshot();
  check('切回对话草稿保留', s.activeTab === '对话' && s.input === 'draft-keep');

  await setViewport(390, 844, false);
  s = await snapshot();
  check('转竖屏删除对话 Tab、输入区回底部', s.layout === '' && s.chatTabs === 0 && s.wrapParent === 'main', JSON.stringify(s));
  check('回到对话后转竖屏关闭面板', s.panelHidden === true);
  check('竖屏草稿保留', s.input === 'draft-keep');
  check('竖屏消息区可用', s.msgs.h > 250, s.msgs.h + 'px');

  await setViewport(844, 390, true);
  s = await snapshot();
  check('再转横屏只有一份对话 Tab', s.layout === 'phone-landscape' && s.chatTabs === 1 && s.activeTab === '对话');
  check('再转横屏草稿保留', s.input === 'draft-keep');

  await setViewport(932, 430, true);
  s = await snapshot();
  check('932 消息区 ≥ 350px', s.msgs.h >= 350, s.msgs.h + 'px');

  await setViewport(667, 375, true);
  s = await snapshot();
  check('667 消息区 ≥ 300px', s.msgs.h >= 300, s.msgs.h + 'px');
  check('667 无横向溢出', s.overflow <= 0, String(s.overflow));

  // 横屏里主动看文件，再转竖屏：右栏应保留在文件 Tab，不能从脚下抽走。
  await setViewport(844, 390, true);
  await sleep(600);
  await evalIn(`document.querySelector('.fp-tab[data-id="files"] .fp-tab-label').click(); true`);
  await sleep(700);
  await setViewport(390, 844, false);
  s = await snapshot();
  check('看文件后转竖屏保留面板', s.panelHidden === false && s.wrapParent === 'main', JSON.stringify({ panel: s.panelHidden, tab: s.activeTab }));

  // 输入框有焦点时转屏，焦点要回到同一个 textarea。
  await setViewport(844, 390, true);
  await sleep(700);
  await evalIn(`document.querySelector('#input').focus(); true`);
  await sleep(200);
  await setViewport(390, 844, false);
  await sleep(500);
  const focus = await evalIn(`document.activeElement?.id || ''`);
  check('转屏后恢复输入焦点', focus === 'input', focus);
  check('无脚本错误', errors.length === 0, errors.join(' | '));
} finally {
  ws.close();
  chrome.kill('SIGKILL');
}

const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} PASS`);
process.exit(failed.length ? 1 : 0);
