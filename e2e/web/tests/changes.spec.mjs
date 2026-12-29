// 右侧面板「变更」页（Git 状态分组、diff 标签、工作区/已暂存版本切换）与
// 分支显示/切换（新会话可选、会话开始后只读）。
import { execFileSync } from 'node:child_process';
import {
  test, expect, WORKDIR, setScenario, apiPost, openApp, newChat, sendMessage, waitTurnDone,
} from './helpers.mjs';

test('CHANGES-01 变更分组 + diff 标签 + 版本切换', async ({ page, request }) => {
  await apiPost(request, '/api/settings', { changesTab: true });
  try {
    await openApp(page);
    await page.locator('#btn-files').click();

    // 打开设置后右侧栏出现「变更」固定标签。
    const strip = page.locator('#fp-tabstrip');
    // 标签文字是「变更」，后面跟着未提交文件数徽标（如「变更4」）。
    await expect(strip.locator('.fp-tab[data-id="changes"] .fp-tab-label')).toContainText('变更');
    await strip.locator('[data-activate="changes"]').click();

    // --- 分组：已暂存的更改 / 更改 / 未跟踪（临时仓库没有冲突） ---
    const box = page.locator('#fp-changes');
    await expect(box.locator('.chg-group')).toHaveCount(3);
    expect(await box.locator('.chg-group > span:first-child').allTextContents())
      .toEqual(['已暂存的更改', '更改', '未跟踪']);
    await expect(box.locator('.git-chg[data-path="docs/staged.md"]')).toHaveCount(1);
    await expect(box.locator('.git-chg[data-path="src/app.js"]')).toHaveCount(1);
    await expect(box.locator('.git-chg[data-path="untracked.txt"]')).toHaveCount(1);
    // both.txt 同时有暂存与工作区改动 → 两行（各属一组）。
    await expect(box.locator('.git-chg[data-path="both.txt"]')).toHaveCount(2);
    // 改动行带增删行数。
    await expect(box.locator('.git-chg[data-path="src/app.js"] .chg-add')).toHaveCount(1);
    await expect(box.locator('.git-chg[data-path="both.txt"][data-side="staged"] .chg-add')).toHaveCount(1);

    // --- 点击 both.txt 的工作区行 → 打开改动标签 ---
    await box.locator('.git-chg[data-path="both.txt"][data-side="worktree"]').click();
    const diffTab = page.locator('#agent-tabs .agent-tab-file[data-id="diff:both.txt"]');
    await expect(diffTab).toBeVisible();
    await expect(diffTab).toHaveClass(/is-active/);
    await expect(page.locator('#fp-diff-title')).toHaveText('both.txt');
    await expect(page.locator('#fp-diff-sides')).toBeVisible();
    await expect(page.locator('#fp-diff-sides button[data-side="worktree"]')).toHaveClass(/active/);
    await expect(page.locator('#fp-diff-body .diff-line.add')).toContainText('worktree 改动');

    // 同文件再次点击不重复开标签。
    await box.locator('.git-chg[data-path="both.txt"][data-side="staged"]').click();
    await expect(diffTab).toHaveCount(1);
    await expect(page.locator('#fp-diff-sides button[data-side="staged"]')).toHaveClass(/active/);
    await expect(page.locator('#fp-diff-body')).toContainText('staged 改动');
    await expect(page.locator('#fp-diff-body')).not.toContainText('worktree 改动');

    // 在标签内切回「工作区」版本。
    await page.locator('#fp-diff-sides button[data-side="worktree"]').click();
    await expect(page.locator('#fp-diff-sides button[data-side="worktree"]')).toHaveClass(/active/);
    await expect(page.locator('#fp-diff-body .diff-line.add')).toContainText('worktree 改动');

    // --- 只有工作区改动的文件：没有版本切换（单侧） ---
    await box.locator('.git-chg[data-path="src/app.js"][data-side="worktree"]').click();
    await expect(page.locator('#agent-tabs .agent-tab-file[data-id="diff:src/app.js"]')).toBeVisible();
    await expect(page.locator('#fp-diff-title')).toHaveText('src/app.js');
    await expect(page.locator('#fp-diff-sides')).toBeHidden();
    await expect(page.locator('#fp-diff-body')).toContainText('!');
  } finally {
    await apiPost(request, '/api/settings', { changesTab: false });
  }
});

test('GIT-01 分支显示：新会话可选、会话开始后只读', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);

  // 新会话前：分支下拉显示当前分支 main，菜单里能选 feature。
  const picker = page.locator('#dd-branch');
  await expect(picker).toBeVisible();
  await expect(picker.locator('.dd-label')).toHaveText('main');
  await picker.locator('.dd-trigger').click();
  await expect(picker.locator('.dd-menu')).toBeVisible();
  const options = await picker.locator('.dd-item-label').allTextContents();
  expect(options).toEqual(expect.arrayContaining(['main', 'feature']));
  await page.keyboard.press('Escape');
  await expect(picker.locator('.dd-menu')).toBeHidden();

  // 会话开始后分支只读：下拉隐藏，只读文本显示当前分支。
  await newChat(page);
  await sendMessage(page, '通知');
  await waitTurnDone(page);
  await expect(picker).toBeHidden();
  const ro = page.locator('#branch-ro');
  await expect(ro).toBeVisible();
  await expect(ro.locator('#branch-ro-name')).toHaveText('main');
});

// 回归缺陷 D-02（见 e2e/NOTES.md）：checkoutBranch() 的 cwd 必须走 query，
// 服务端 handleGitCheckout 只读 query 里的 cwd。
test('GIT-02 分支切换（下拉选 feature）', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);

  try {
    const picker = page.locator('#dd-branch');
    await expect(picker.locator('.dd-label')).toHaveText('main');
    await picker.locator('.dd-trigger').click();
    await expect(picker.locator('.dd-menu')).toBeVisible();
    await picker.locator('.dd-item', { hasText: 'feature' }).click();

    await expect(page.locator('#toast')).toHaveText('已切换到分支 feature');
    await expect(picker.locator('.dd-label')).toHaveText('feature');

    // 会话开始后只读显示切过去的分支。
    await newChat(page);
    await sendMessage(page, '通知');
    await waitTurnDone(page);
    await expect(page.locator('#dd-branch')).toBeHidden();
    await expect(page.locator('#branch-ro #branch-ro-name')).toHaveText('feature');
  } finally {
    // 还原分支，避免影响同一 temp 工作区上的后续用例。
    execFileSync('git', ['-C', WORKDIR, 'checkout', '-q', 'main']);
  }
});
