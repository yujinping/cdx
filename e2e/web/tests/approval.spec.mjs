// 审批链路：假 codex 发出 item/commandExecution/requestApproval → 审批卡片 →
// 允许一次 / 拒绝 / Esc 拒绝最靠前一条。
import {
  test, expect, setScenario, openApp, newChat, sendMessage, waitTurnDone,
} from './helpers.mjs';

// 回归缺陷 D-01（见 e2e/NOTES.md）：respond() 必须把载荷包进 result，
// 否则服务端收到空 result、假 codex 读不到 decision → 一律按 declined 处理。
test('APPROVAL-01 审批卡片 → 允许一次', async ({ page }) => {
  setScenario('default', 0.05);
  await openApp(page);
  await newChat(page);

  await sendMessage(page, '执行命令');

  const card = page.locator('#approvals .approval[data-rid]').first();
  await expect(card).toBeVisible();
  await expect(card).toHaveAttribute('role', 'alertdialog');
  await expect(card).toHaveAttribute('aria-label', '命令执行审批');
  await expect(card.locator('.approval-head h4')).toHaveText('需要批准：执行命令');
  await expect(card.locator('.cmd-line')).toContainText('curl http://example.com');
  await expect(card.locator('.cmd-meta')).toContainText('/tmp');
  await expect(card.locator('.reason')).toContainText('network');
  for (const name of ['允许一次', '本会话都允许', '拒绝', '取消本回合']) {
    await expect(card.getByRole('button', { name })).toBeVisible();
  }

  await card.locator('[data-decision="accept"]').click();
  await waitTurnDone(page);
  await expect(page.locator('#approvals .approval')).toHaveCount(0);
  const cmds = page.locator('#messages .item.cmd');
  await expect(cmds).toHaveCount(1);
  await expect(cmds.last()).toContainText('完成');
  await expect(cmds.last()).toContainText('curl http://example.com');
});

test('APPROVAL-02 审批卡片 → 拒绝 / Esc 拒绝最靠前一条', async ({ page }) => {
  setScenario('default', 0.05);
  await openApp(page);
  await newChat(page);

  // --- 第一轮：审批卡片出现 → 拒绝 ---
  await sendMessage(page, '执行命令');

  const card = page.locator('#approvals .approval[data-rid]').first();
  await expect(card).toBeVisible();
  await expect(card).toHaveAttribute('role', 'alertdialog');
  await expect(card).toHaveAttribute('aria-label', '命令执行审批');
  await expect(card.locator('.approval-head h4')).toHaveText('需要批准：执行命令');
  await expect(card.locator('.cmd-line')).toContainText('curl http://example.com');
  await expect(card.locator('.cmd-meta')).toContainText('/tmp');
  await expect(card.locator('.reason')).toContainText('network');
  // 四个决策按钮齐全。
  for (const name of ['允许一次', '本会话都允许', '拒绝', '取消本回合']) {
    await expect(card.getByRole('button', { name })).toBeVisible();
  }

  await card.locator('[data-decision="decline"]').click();
  await waitTurnDone(page);
  await expect(page.locator('#approvals .approval')).toHaveCount(0);
  const cmds = page.locator('#messages .item.cmd');
  await expect(cmds).toHaveCount(1);
  await expect(cmds.last()).toContainText('已拒绝');

  // --- 第二轮：Esc 拒绝最靠前一条审批 ---
  await sendMessage(page, '再执行一次');
  await expect(page.locator('#approvals .approval[data-rid]').first()).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.locator('#toast')).toHaveText('已拒绝 1 条审批（Esc）');
  await waitTurnDone(page);
  await expect(cmds).toHaveCount(2);
  await expect(cmds.last()).toContainText('已拒绝');
  await expect(page.locator('#approvals .approval')).toHaveCount(0);
});
