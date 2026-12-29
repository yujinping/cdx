// 会话内全文搜索（Cmd+F → 扫描 rollout → 命中列表 → 点击跳转高亮）与
// 快速切换会话浮层（Cmd+K → 标题/路径过滤 → Enter 切换）。
import {
  test, expect, setScenario, openApp, newChat, sendMessage, waitTurnDone,
} from './helpers.mjs';

test('SEARCH-01 会话内搜索跳转', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await newChat(page);

  // 发一轮包含搜索词的对话：假 codex 会把用户消息与回答写进 rollout JSONL，
  // /api/thread-search 才能扫到（turn/completed 之前已完成落盘）。
  await sendMessage(page, 'alpha 搜索词 beta');
  await waitTurnDone(page);

  // 输入框聚焦时 Cmd+F 不触发搜索；先点会话区把焦点移出可编辑元素。
  await page.locator('#messages').click();
  await page.keyboard.press('Meta+f');
  await expect(page.locator('#msg-search')).toBeVisible();

  // 输入搜索词 → 200ms 防抖后请求 /api/thread-search。
  await page.locator('#msg-search-input').fill('搜索词');
  const hits = page.locator('#msg-search-results .msg-search-hit');
  await expect(hits.first()).toBeVisible();
  await expect(page.locator('#msg-search-count')).toHaveText(/^\d+ 条/);
  await expect(hits.first().locator('.hit-role').first()).toHaveText('你');
  await expect(hits.first().locator('.hit-snippet')).toContainText('搜索词');

  // 点击命中行 → 滚动到对应消息并高亮（flash 类；约 1.3s 后自动清除）。
  await hits.first().click();
  await expect(page.locator('#messages .item.flash')).toHaveCount(1);

  // Esc 关闭搜索条并隐藏结果。
  await page.locator('#msg-search-input').press('Escape');
  await expect(page.locator('#msg-search')).toBeHidden();
  await expect(page.locator('#msg-search-results')).toBeHidden();
});

test('SWITCH-01 Cmd+K 快速切换会话', async ({ page }) => {
  await openApp(page);

  // Cmd+K 打开浮层，列出侧栏里的会话（假 codex 内置 t1 测试会话 / t2 第二个会话）。
  await page.keyboard.press('Meta+k');
  await expect(page.locator('#quick-switch')).toBeVisible();
  const rows = page.locator('#quick-switch-list .quick-switch-row');
  await expect(rows.first()).toBeVisible();
  await expect(page.locator('.quick-switch-row[data-quick-id="t1"] .qs-title')).toHaveText('测试会话');
  await expect(page.locator('.quick-switch-row[data-quick-id="t2"] .qs-title')).toHaveText('第二个会话');
  // 每行同时展示标题与工作区路径。
  await expect(page.locator('.quick-switch-row[data-quick-id="t2"] .qs-path')).toContainText('/tmp');

  // 输入过滤：只剩 t2 一行（用“第二个”避免命中别处创建的「第二轮提问」），
  // ↓/↑ 与 Enter 在输入框内生效。
  await page.locator('#quick-switch-input').fill('第二个');
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toHaveAttribute('data-quick-id', 't2');
  await expect(rows.first()).toHaveClass(/active/);

  await page.locator('#quick-switch-input').press('Enter');
  await expect(page.locator('#quick-switch')).toBeHidden();
  // 切换后顶栏标题跟随目标会话（thread/resume 返回 name）。
  await expect(page.locator('#thread-title')).toHaveText('第二个会话');
});
