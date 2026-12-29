// 设置开关（服务端 settings.json 持久化）、深/浅色主题切换与持久化、
// 图片附件（粘贴 / 拖入、去重提示、随消息以 localImage 发给 app-server）。
import fs from 'node:fs';
import path from 'node:path';
import {
  test, expect, STATE_DIR, REAL_WORKDIR, setScenario, openApp, newChat,
  sendMessage, waitTurnDone, waitBooted,
} from './helpers.mjs';

const settingsFile = () => path.join(STATE_DIR, 'settings.json');

function readSettings() {
  try {
    return JSON.parse(fs.readFileSync(settingsFile(), 'utf8'));
  } catch {
    return {};
  }
}

async function ensureFilePanel(page) {
  if (!(await page.locator('#filepanel').isVisible())) {
    await page.locator('#btn-files').click();
  }
  await expect(page.locator('#filepanel')).toBeVisible();
  await page.locator('#fp-tabstrip [data-activate="files"]').click();
}

test('SETTINGS-01 设置开关持久化（服务端 settings.json）', async ({ page }) => {
  await openApp(page);

  // 默认值：隐藏 .gitignore 忽略的文件 = 开；右侧栏显示「变更」= 关。
  await page.locator('#btn-settings').click();
  await expect(page.locator('#settings')).toBeVisible();
  await expect(page.locator('#settings-gitignore')).toBeChecked();
  await expect(page.locator('#settings-changes')).not.toBeChecked();

  // 打开「右侧栏显示变更」→ 落盘到 settings.json，刷新后右栏出现「变更」固定标签。
  await page.locator('#settings-changes').check();
  await expect.poll(() => readSettings().changesTab, { timeout: 5000 }).toBe(true);
  await page.locator('#settings-done').click();
  await expect(page.locator('#settings')).toBeHidden();

  await page.reload();
  await waitBooted(page);
  await ensureFilePanel(page);
  await expect(page.locator('#fp-tabstrip .fp-tab[data-id="changes"]')).toHaveCount(1);
  await expect(page.locator('#fp-tabstrip .fp-tab[data-id="files"]')).toHaveCount(1);

  // 关掉「隐藏 .gitignore 忽略的文件」→ 落盘；刷新后文件树恢复被忽略的 ignored.log。
  await page.locator('#btn-settings').click();
  await expect(page.locator('#settings')).toBeVisible();
  await expect(page.locator('#settings-gitignore')).toBeChecked();
  await page.locator('#settings-gitignore').uncheck();
  await expect.poll(() => readSettings().gitIgnoreFilter, { timeout: 5000 }).toBe(false);
  await page.locator('#settings-done').click();
  await expect(page.locator('#settings')).toBeHidden();

  await page.reload();
  await waitBooted(page);
  await ensureFilePanel(page);
  await expect(page.locator(`#fp-tree .fp-row[data-path="${REAL_WORKDIR}/ignored.log"]`)).toBeVisible();
});

test('THEME-01 深浅切换并持久化', async ({ page }) => {
  await openApp(page);

  const initial = await page.evaluate(() => document.documentElement.dataset.theme);
  expect(['light', 'dark']).toContain(initial);
  const toggled = initial === 'light' ? 'dark' : 'light';

  await page.locator('#btn-theme').click();
  expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe(toggled);
  // 选择写入 localStorage（codex-web:theme），刷新后仍保持。
  const stored = await page.evaluate(() => localStorage.getItem('codex-web:theme'));
  expect(JSON.parse(stored)).toBe(toggled);

  await page.reload();
  await waitBooted(page);
  expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe(toggled);

  // 再点一次切回去，仍持久化。
  await page.locator('#btn-theme').click();
  expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe(initial);
});

// 1x1 PNG（内容不同 → 服务端按内容哈希落盘为不同文件，用于「相同图片去重」断言）。
const PNG_A = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Wl2Z5sAAAAASUVORK5CYII=';
const PNG_B = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';

async function pasteImage(page, b64, name) {
  await page.evaluate(({ b64, name }) => {
    const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
    const file = new File([bytes], name, { type: 'image/png' });
    const dt = new DataTransfer();
    dt.items.add(file);
    const ev = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(ev, 'clipboardData', { value: { files: dt.files } });
    document.querySelector('#input').dispatchEvent(ev);
  }, { b64, name });
}

async function dropImage(page, b64, name) {
  await page.evaluate(({ b64, name }) => {
    const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
    const file = new File([bytes], name, { type: 'image/png' });
    const dt = new DataTransfer();
    dt.items.add(file);
    const target = document.querySelector('#main');
    for (const type of ['dragenter', 'dragover', 'drop']) {
      target.dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true, dataTransfer: dt }));
    }
  }, { b64, name });
}

test('IMG-01 粘贴/拖入图片附件', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await newChat(page);

  await page.locator('#input').click();
  await pasteImage(page, PNG_A, 'tiny.png');

  // 粘贴 PNG → 上传（服务端按内容哈希命名）→ 附件区出现一枚图片 chip。
  const attachments = page.locator('#attachments');
  const chips = attachments.locator('.img-chip');
  await expect(attachments).toBeVisible();
  await expect(chips).toHaveCount(1);
  await expect(chips.first().locator('span')).toHaveText('tiny.png');
  const firstSrc = await chips.first().locator('img').getAttribute('src');
  const firstName = firstSrc.split('/').pop();
  expect(firstName).toMatch(/^[a-f0-9]{64}\.png$/);

  // 再粘同一张：内容哈希相同 → 不重复加，只提示一次。
  await pasteImage(page, PNG_A, 'tiny.png');
  await expect(page.locator('#toast')).toHaveText('相同图片已在附件中');
  await expect(chips).toHaveCount(1);

  // 拖入另一张图片到主区域 → 第 2 枚 chip。
  await dropImage(page, PNG_B, 'other.png');
  await expect(chips).toHaveCount(2);
  await expect(chips.nth(1).locator('span')).toHaveText('other.png');
  const secondSrc = await chips.nth(1).locator('img').getAttribute('src');
  const secondName = secondSrc.split('/').pop();
  expect(secondName).not.toBe(firstName);

  // 附上文字一起发送：附件区清空，app-server 收到的 turn/start input 同时带
  // 文本和两个 localImage（路径即上传落盘的文件）。
  await page.locator('#input').fill('看看这两张图');
  await page.locator('#input').press('Enter');
  await waitTurnDone(page);
  await expect(attachments).toBeHidden();

  const lastTurn = JSON.parse(fs.readFileSync(path.join(STATE_DIR, 'fake-last-turn.json'), 'utf8'));
  expect(lastTurn.input).toEqual(expect.arrayContaining([
    expect.objectContaining({ type: 'text', text: '看看这两张图' }),
  ]));
  const images = lastTurn.input.filter((p) => p.type === 'localImage');
  expect(images).toHaveLength(2);
  const paths = images.map((p) => p.path);
  expect(paths.some((p) => p.endsWith('/' + firstName))).toBe(true);
  expect(paths.some((p) => p.endsWith('/' + secondName))).toBe(true);
});
