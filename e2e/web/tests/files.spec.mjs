// 右侧面板：文件树懒加载展开、Markdown 预览/源码切换、Shift+单击插入 @、
// 右键菜单（复制相对/绝对路径）、工作区根行菜单；会话区文件标签的打开/关闭。
import {
  test, expect, REAL_WORKDIR, openApp,
} from './helpers.mjs';

const DIR = REAL_WORKDIR;
const readClipboard = (page) => page.evaluate(() => navigator.clipboard.readText());

// Markdown 预览：md2x 可用时升级为 sandbox iframe，否则退回页面内渲染的 .md；
// 两种形态都算「预览」，断言标题文字即可。
async function expectMarkdownHeading(page, text) {
  await expect.poll(async () => {
    const inline = page.locator('#fp-view-body .md h1');
    if (await inline.count()) return (await inline.first().textContent())?.trim() || '';
    const inFrame = page.frameLocator('#fp-view-body iframe.fp-md2x-frame').locator('h1');
    try {
      if (await inFrame.count()) return (await inFrame.first().textContent())?.trim() || '';
    } catch { /* iframe 还没就绪 */ }
    return '';
  }, { timeout: 8000 }).toBe(text);
}

test('FILES-01 文件树展开 + 预览 + 右键菜单', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await openApp(page);

  // --- 打开右侧栏：文件树加载当前工作区 ---
  await page.locator('#btn-files').click();
  await expect(page.locator('#filepanel')).toBeVisible();
  const row = (p) => page.locator(`#fp-tree .fp-row[data-path="${p}"]`);
  await expect(row(`${DIR}/src`)).toBeVisible();
  await expect(row(`${DIR}/README.md`)).toBeVisible();
  // 默认按 .gitignore 隐藏被忽略的文件。
  await expect(row(`${DIR}/ignored.log`)).toHaveCount(0);

  // --- 懒加载展开 src 目录 ---
  await expect(row(`${DIR}/src`)).toHaveAttribute('aria-expanded', 'false');
  await row(`${DIR}/src`).click();
  await expect(row(`${DIR}/src`)).toHaveAttribute('aria-expanded', 'true');
  await expect(row(`${DIR}/src/app.js`)).toBeVisible();

  // --- 单击文件 → 打开预览标签并显示内容 ---
  await row(`${DIR}/src/app.js`).click();
  const appTab = page.locator(`#agent-tabs .agent-tab-file[data-id="view:${DIR}/src/app.js"]`);
  await expect(appTab).toBeVisible();
  await expect(appTab).toHaveClass(/is-active/);
  await expect(page.locator('#fp-view-title')).toHaveText('app.js');
  await expect(page.locator('#fp-view-body')).toContainText('hello');
  // 非 Markdown 没有「预览/源码」切换按钮。
  await expect(page.locator('#fp-view-mode')).toBeHidden();

  // --- Markdown：默认预览，源码/预览可来回切换 ---
  await row(`${DIR}/README.md`).click();
  await expect(page.locator('#fp-view-title')).toHaveText('README.md');
  await expect(page.locator('#fp-view-mode')).toBeVisible();
  await expect(page.locator('#fp-view-mode')).toHaveText('源码');
  await expectMarkdownHeading(page, 'E2E 样例工作区');
  await page.locator('#fp-view-mode').click();
  await expect(page.locator('#fp-view-mode')).toHaveText('预览');
  await expect(page.locator('#fp-view-body')).toContainText('# E2E 样例工作区');
  await page.locator('#fp-view-mode').click();
  await expect(page.locator('#fp-view-mode')).toHaveText('源码');
  await expectMarkdownHeading(page, 'E2E 样例工作区');

  // --- Shift+单击文件 → 把 @相对路径 插入输入框 ---
  await row(`${DIR}/src/app.js`).click({ modifiers: ['Shift'] });
  await expect(page.locator('#input')).toHaveValue('@src/app.js ');
  await expect(page.locator('#toast')).toHaveText('已添加 @src/app.js');

  // --- 右键文件 → 文件菜单 ---
  const menu = page.locator('#ctx-menu');
  await row(`${DIR}/src/app.js`).click({ button: 'right' });
  await expect(menu).toBeVisible();
  const topLabels = () => menu.locator('.cm-wrap > .cm-item .cm-label').allTextContents();
  const labels = await topLabels();
  for (const wanted of ['添加到会话', '打开文件', '使用终端打开', '复制相对路径', '复制绝对路径']) {
    expect(labels).toContain(wanted);
  }
  expect(labels.some((t) => t === '在 Finder 中显示' || t === '在文件管理器中显示')).toBe(true);

  await menu.locator('.cm-wrap > .cm-item', { hasText: '复制相对路径' }).click();
  await expect(page.locator('#toast')).toHaveText('已复制相对路径');
  expect(await readClipboard(page)).toBe('src/app.js');

  await row(`${DIR}/src/app.js`).click({ button: 'right' });
  await expect(menu).toBeVisible();
  await menu.locator('.cm-wrap > .cm-item', { hasText: '复制绝对路径' }).click();
  await expect(page.locator('#toast')).toHaveText('已复制绝对路径');
  expect(await readClipboard(page)).toBe(`${DIR}/src/app.js`);

  // --- 工作区根行：左键复制完整路径，右键打开文件夹菜单 ---
  await page.locator('#fp-head').click();
  await expect(page.locator('#toast')).toHaveText(`已复制工作区路径：${DIR}`);
  expect(await readClipboard(page)).toBe(DIR);

  await page.locator('#fp-head').click({ button: 'right' });
  await expect(menu).toBeVisible();
  const rootLabels = await topLabels();
  expect(rootLabels).toContain('添加到会话');
  expect(rootLabels).toContain('复制绝对路径');
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
});

test('TABS-01 文件标签打开/关闭（相邻切换、中键）', async ({ page }) => {
  await openApp(page);
  await page.locator('#btn-files').click();
  const row = (p) => page.locator(`#fp-tree .fp-row[data-path="${p}"]`);
  await expect(row(`${DIR}/src`)).toBeVisible();
  await row(`${DIR}/src`).click();
  await expect(row(`${DIR}/src/app.js`)).toBeVisible();

  // 打开两个文件标签。
  await row(`${DIR}/README.md`).click();
  await row(`${DIR}/src/app.js`).click();
  const tabs = page.locator('#agent-tabs .agent-tab-file');
  await expect(tabs).toHaveCount(2);
  const readmeTab = page.locator(`#agent-tabs .agent-tab-file[data-id="view:${DIR}/README.md"]`);
  const appTab = page.locator(`#agent-tabs .agent-tab-file[data-id="view:${DIR}/src/app.js"]`);
  await expect(appTab).toHaveClass(/is-active/);
  await expect(readmeTab).not.toHaveClass(/is-active/);

  // 关闭当前标签（app.js）→ 自动切到相邻的 README 标签。
  await page.locator('#agent-tabs .agent-tab-file.is-active .agent-tab-x').click();
  await expect(tabs).toHaveCount(1);
  await expect(appTab).toHaveCount(0);
  await expect(readmeTab).toHaveClass(/is-active/);
  await expect(page.locator('#fp-view-title')).toHaveText('README.md');

  // 中键关闭最后一个标签 → 回到会话视图。
  await readmeTab.click({ button: 'middle' });
  await expect(tabs).toHaveCount(0);
  await expect(page.locator('#file-view')).toBeHidden();
  await expect(page.locator('#messages')).toBeVisible();
  await expect(page.locator('#agent-tabs .agent-tab[data-act="tab-main"]')).toHaveClass(/is-active/);

  // 右侧栏的固定标签（文件/变更）不可关闭：没有关闭按钮。
  await expect(page.locator('#fp-tabstrip .fp-tab[data-id="files"] .fp-tab-label')).toHaveText('文件');
  await expect(page.locator('#fp-tabstrip .fp-tab .agent-tab-x')).toHaveCount(0);
});
