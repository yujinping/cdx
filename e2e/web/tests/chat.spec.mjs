// 对话核心链路：发送 → 流式回答 → 完成、排队/停止、@ 文件补全、编辑重发（分叉）、
// 错误条 + 重试、诊断。
import {
  test, expect, WORKDIR, setScenario, openApp, newChat, sendMessage, waitTurnDone,
} from './helpers.mjs';

test('CHAT-01 新会话发送 → 流式回答 → 完成', async ({ page }) => {
  setScenario('slow', 0.15);
  await openApp(page);
  await newChat(page);

  await sendMessage(page, '你好');

  // 用户消息与流式回答内容都进入会话区；回合运行中发送按钮是「停止」。
  await expect(page.locator('#messages .item.user .msg-body')).toContainText('你好');
  await expect(page.locator('#messages .item.agent .msg-body')).toContainText('收到');
  await expect(page.locator('#btn-send')).toHaveAttribute('aria-label', '停止');

  // 流式结束后得到完整回答，按钮恢复「发送」。
  await expect(page.locator('#messages .item.agent .msg-body')).toHaveText('收到，这是慢速流式回答');
  await waitTurnDone(page);
});

test('CHAT-02 排队与停止（Cmd+.）', async ({ page }) => {
  setScenario('slow', 0.2);
  await openApp(page);
  await newChat(page);

  await sendMessage(page, '第一条');
  await expect(page.locator('#btn-send')).toHaveAttribute('aria-label', '停止');

  // 回合运行中再按 Enter → 进入排队，不打断当前回合。
  await sendMessage(page, '第二条');
  await expect(page.locator('#queue .queue-item')).toHaveCount(1);
  await expect(page.locator('#queue .queue-item .q-text')).toHaveText('第二条');
  await expect(page.locator('#toast')).toHaveText('已加入队列，本轮结束后自动发送');
  await expect(page.locator('#messages .item.user')).toHaveCount(1);

  // 点队列上的 ✕ 移除排队消息。
  await page.locator('#queue [data-remove-queue]').click();
  await expect(page.locator('#queue .queue-item')).toHaveCount(0);

  // 再排一条，然后用 Cmd+. 停止：队列一并清空。
  await sendMessage(page, '第三条');
  await expect(page.locator('#queue .queue-item')).toHaveCount(1);
  await page.keyboard.press('Meta+.');
  await expect(page.locator('#toast')).toHaveText('已停止，排队的消息也一并清空');
  await expect(page.locator('#queue .queue-item')).toHaveCount(0);

  // 假 codex 的 slow 回合会自然跑完，最终回到空闲态。
  await waitTurnDone(page);
});

test('CHAT-03 @ 文件补全插入', async ({ page }) => {
  await openApp(page);
  await newChat(page);

  const input = page.locator('#input');
  await input.click();
  await input.fill('@app');

  // 输入 @ 后弹当前工作区文件列表，q 过滤命中 src/app.js。
  const item = page.locator('#file-pop .file-pop-item[data-file="src/app.js"]');
  await expect(item).toBeVisible();
  await expect(page.locator('#file-pop')).toBeVisible();

  // Enter 插入 @相对路径 到输入框并关闭浮层。
  await input.press('Enter');
  await expect(input).toHaveValue('@src/app.js ');
  await expect(page.locator('#file-pop')).toBeHidden();
});

test('CHAT-04 编辑重发（分叉）', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await newChat(page);

  await sendMessage(page, '第一轮提问');
  await waitTurnDone(page);
  await sendMessage(page, '第二轮提问');
  await waitTurnDone(page);

  // 重新载入会话，让每条消息都带上「属于哪一轮 / 上一轮」定位信息。
  await page.reload();
  await expect(page.locator('#messages .item.user')).toHaveCount(2);
  const beforeThreadId = await page.evaluate(() => window.cdxDiag().threadId);

  // 编辑第二条用户消息：服务端 fork 到这条消息之前（保留第一轮），
  // 新会话里把原文填回输入框并重新发送；原会话保留。
  const second = page.locator('#messages .item.user').nth(1);
  await second.hover();
  await second.locator('[data-edit-msg]').click();

  await expect(page.locator('#toast')).toHaveText('已回到这条消息之前，正在重新发送');
  const afterThreadId = await page.evaluate(() => window.cdxDiag().threadId);
  expect(afterThreadId).not.toBe(beforeThreadId);
  // 分叉保留了被编辑消息之前的历史：第一轮 + 重新发送的第二轮。
  await expect(page.locator('#messages .item.user')).toHaveCount(2);
  await expect(page.locator('#messages .item.user .msg-body').nth(0)).toHaveText('第一轮提问');
  await expect(page.locator('#messages .item.user .msg-body').nth(1)).toHaveText('第二轮提问');
  await expect(page.locator('#messages .item.agent .msg-body')).toHaveCount(2);
  await expect(page.locator('#messages .item.agent .msg-body').nth(1)).toContainText('收到，已处理');
  await waitTurnDone(page);
  // 原会话仍在左侧列表里（分叉不删除原会话）。
  await expect(page.locator(`.thread-item[data-id="${beforeThreadId}"]`)).toHaveCount(1);
});

test('ERR-01 错误条 + 重试', async ({ page }) => {
  setScenario('error');
  await openApp(page);
  await newChat(page);

  await sendMessage(page, '触发错误');

  const banner = page.locator('#error-banner');
  await expect(banner).toBeVisible();
  await expect(page.locator('#error-banner-text')).toContainText('fake codex 出错');
  await expect(page.locator('#error-banner-retry')).toBeVisible();
  // 失败后原文回到输入框，方便重试。
  await expect(page.locator('#input')).toHaveValue('触发错误');

  // 换回正常场景后点「重试」：发送成功、错误条消失。
  setScenario('plain', 0.05);
  await page.locator('#error-banner-retry').click();
  await expect(page.locator('#messages .item.agent .msg-body')).toContainText('收到，已处理');
  await expect(banner).toBeHidden();
  await waitTurnDone(page);
});

test('DIAG-01 诊断', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await newChat(page);
  await sendMessage(page, '你好');
  await waitTurnDone(page);

  // 浏览器侧：cdxDiag() 返回已加载条目 / DOM 节点 / Markdown 缓存等计数。
  const diag = await page.evaluate(() => window.cdxDiag());
  expect(diag.threadId).toBeTruthy();
  expect(diag.items).toBeGreaterThanOrEqual(2);
  expect(diag.domItemNodes).toBeGreaterThanOrEqual(2);
  expect(typeof diag.documentNodes).toBe('number');
  expect(typeof diag.markdownCache.entries).toBe('number');
  expect(typeof diag.markdownCache.chars).toBe('number');
  expect(typeof diag.pendingPaint).toBe('number');
  expect(typeof diag.trimmed).toBe('boolean');

  // 服务端：GET /api/diag 返回 cdx / app-server 进程诊断，不含会话正文。
  const srv = await page.evaluate(() => fetch('/api/diag').then((r) => r.json()));
  expect(srv.ok).toBe(true);
  expect(srv.cdxRssBytes).toBeGreaterThan(0);
  expect(srv.goroutines).toBeGreaterThan(0);
  expect(typeof srv.uptimeMs).toBe('number');
  expect(srv.appServer).toBeTruthy();
});
