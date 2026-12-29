// e2e/web/tests/helpers.mjs — Web E2E 共用工具：认证、临时工作区、假 codex 场景控制。
import { test as base, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';

export const WORKDIR = process.env.CDX_E2E_WORKDIR || '';
// 服务端会把工作区路径 resolve 成真实路径（macOS 上 /var → /private/var），
// 文件树 data-path、标签 id 与复制出来的绝对路径都用真实路径，断言前先对齐。
export const REAL_WORKDIR = WORKDIR && fs.existsSync(WORKDIR) ? fs.realpathSync(WORKDIR) : WORKDIR;
export const STATE_DIR = process.env.CDX_STATE_DIR || '';
export const TOKEN = STATE_DIR ? fs.readFileSync(path.join(STATE_DIR, 'token'), 'utf8').trim() : '';

const AUTH_HEADERS = { 'X-Auth-Token': TOKEN };
const WRITE_HEADERS = { 'X-Auth-Token': TOKEN, 'X-Codex-Web': '1' };

/** 直接读/写假 codex 的动态控制文件（$CDX_STATE_DIR/fake-*）。 */
export function setScenario(scenario, delay = null) {
  if (!STATE_DIR) return;
  fs.writeFileSync(path.join(STATE_DIR, 'fake-scenario'), String(scenario));
  if (delay != null) {
    fs.writeFileSync(path.join(STATE_DIR, 'fake-delay'), String(delay));
  }
}

export function resetScenario() {
  setScenario('default', 0.2);
}

export async function apiGet(request, url) {
  const res = await request.get(url, { headers: AUTH_HEADERS });
  if (!res.ok()) throw new Error(`GET ${url} -> ${res.status()} ${await res.text()}`);
  return res.json();
}

export async function apiPost(request, url, data) {
  const res = await request.post(url, { headers: WRITE_HEADERS, data });
  if (!res.ok()) throw new Error(`POST ${url} -> ${res.status()} ${await res.text()}`);
  return res.json();
}

/** 把临时 git 工作区加入 cdx 的工作区列表（幂等）。 */
export async function ensureWorkspace(request) {
  if (!WORKDIR) return;
  const j = await apiPost(request, '/api/workspaces', { op: 'add', path: WORKDIR });
  if (!j.ok) throw new Error('添加临时工作区失败: ' + (j.error?.message || JSON.stringify(j)));
}

/** 让当前页面的默认工作区指向临时 git 工作区。 */
export async function seedWorkdir(page) {
  if (!WORKDIR) return;
  await page.addInitScript((dir) => {
    try { localStorage.setItem('codex-web:cwd', JSON.stringify(dir)); } catch { /* ignore */ }
  }, WORKDIR);
}

/** 清掉可能残留的审批请求，避免上一个用例的挂起请求影响下一个用例。 */
export async function clearPending(request) {
  const j = await apiGet(request, '/api/pending');
  for (const p of j.pending || []) {
    await apiPost(request, '/api/respond', { id: p.id, result: { decision: 'decline' } });
  }
}

/** 等首屏 boot 完成（#boot 已移除）且 SSE 已连接。 */
export async function waitBooted(page) {
  await expect(page.locator('#boot')).toHaveCount(0, { timeout: 20_000 });
  await expect(page.locator('#conn-status')).toHaveText('已连接');
}

/** 首次导航必须走 CDX_URL（带 ?token=，302 种 session cookie），之后页面内 API 走 cookie。 */
export async function openApp(page) {
  await page.goto(process.env.CDX_URL);
  await waitBooted(page);
}

/** 把服务端设置恢复默认（隔离上一个用例改过的开关）。 */
export async function resetSettings(request) {
  await apiPost(request, '/api/settings', {
    changesTab: false,
    gitIgnoreFilter: true,
    keepTitleOnShortCommand: true,
  });
}

export async function newChat(page) {
  await page.locator('#btn-new').click();
}

export async function sendMessage(page, text) {
  const input = page.locator('#input');
  await input.click();
  await input.fill(text);
  await input.press('Enter');
}

/** 等当前回合结束：运行中且输入为空时发送按钮的 aria-label 是「停止」，空闲时是「发送」。 */
export async function waitTurnDone(page) {
  await expect(page.locator('#btn-send')).toHaveAttribute('aria-label', '发送');
}

export const test = base;

test.beforeEach(async ({ request, page }) => {
  resetScenario();
  await ensureWorkspace(request);
  await resetSettings(request);
  await seedWorkdir(page);
  await clearPending(request);
});

export { expect };
