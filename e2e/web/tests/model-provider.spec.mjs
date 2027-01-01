// 模型选单按 provider 分组：一级只列 provider、二级只列该 provider 的模型；
// 新线程带 provider 创建、换 provider 先确认再恢复、取消/失败不发送、
// 刷新后线程 provider 以服务端记录为准。假 codex 提供 A/B 与两个 shared。
import fs from 'node:fs';
import path from 'node:path';
import {
  test, expect, STATE_DIR, setScenario, openApp, newChat, sendMessage, waitTurnDone, waitBooted, apiPost,
} from './helpers.mjs';

function writeControl(name, value) {
  fs.writeFileSync(path.join(STATE_DIR, name), String(value));
}

function rpcLog() {
  try {
    return fs.readFileSync(path.join(STATE_DIR, 'fake-rpc.jsonl'), 'utf8')
      .split('\n').filter(Boolean).map((line) => JSON.parse(line));
  } catch {
    return [];
  }
}

const modelLabel = (page) => page.locator('#dd-model .dd-label');

/** 打开模型菜单，收起已展开的 provider，展开目标 provider 后点它的模型叶子。 */
async function pickModel(page, providerName, model) {
  await page.locator('#dd-model .dd-trigger').click();
  const menu = page.locator('#dd-model .dd-menu');
  await expect(menu).toBeVisible();
  while (await menu.locator('.dd-group[aria-expanded="true"]').count()) {
    await menu.locator('.dd-group[aria-expanded="true"]').first().click();
  }
  await menu.locator('.dd-group', { hasText: providerName }).click();
  await menu.locator('.dd-leaf', { hasText: model }).first().click();
  await expect(menu).toBeHidden();
}

async function openThreadByTitle(page, title) {
  await page.locator('#thread-title').click();
  await page.keyboard.press('Meta+k');
  await expect(page.locator('#quick-switch')).toBeVisible();
  await page.locator('#quick-switch-input').fill(title);
  await page.locator('#quick-switch-input').press('Enter');
  await expect(page.locator('#quick-switch')).toBeHidden();
  await expect(page.locator('#thread-title')).toHaveText(title);
}

const turnStarts = () => rpcLog().filter((e) => e.method === 'turn/start');

test('MODEL-PROVIDER-01 一级只列 provider，二级只列该 provider 的模型', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await newChat(page);
  await expect(modelLabel(page)).toHaveText('Provider A · shared');

  await page.locator('#dd-model .dd-trigger').click();
  const menu = page.locator('#dd-model .dd-menu');
  await expect(menu.locator('.dd-group')).toHaveCount(2);
  await expect(menu.locator('.dd-group .dd-item-label')).toHaveText(['Provider A', 'Provider B']);
  // 当前选择 A/shared：A 已展开，二级只有 shared、only-a。
  await expect(menu.locator('.dd-leaf .dd-item-label')).toHaveText(['shared', 'only-a']);

  // 点一级只展开/收起，不提交选择。
  await menu.locator('.dd-group', { hasText: 'Provider A' }).click();
  await expect(menu.locator('.dd-leaf')).toHaveCount(0);
  await expect(modelLabel(page)).toHaveText('Provider A · shared');
  await menu.locator('.dd-group', { hasText: 'Provider B' }).click();
  await expect(menu.locator('.dd-leaf .dd-item-label')).toHaveText(['shared', 'only-b']);
  await expect(modelLabel(page)).toHaveText('Provider A · shared');

  // 叶子才提交完整模型对。
  await menu.locator('.dd-leaf', { hasText: 'shared' }).first().click();
  await expect(modelLabel(page)).toHaveText('Provider B · shared');
});

test('MODEL-PROVIDER-02 新线程 provider 只进 thread/start，同 provider 换模型不 resume', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await newChat(page);
  await pickModel(page, 'Provider B', 'shared');
  await sendMessage(page, '你好 B');
  await waitTurnDone(page);

  const start = rpcLog().filter((e) => e.method === 'thread/start').at(-1);
  expect(start.params.modelProvider).toBe('B');
  expect(start.params.model).toBe('shared');
  const turn1 = turnStarts().at(-1);
  expect(turn1.params.model).toBe('shared');
  expect(turn1.params).not.toHaveProperty('modelProvider');
  expect(turn1.params).not.toHaveProperty('modelSelection');

  // 同一会话改 B 的另一个模型：只有 turn，没有额外 resume。
  const before = rpcLog().length;
  await pickModel(page, 'Provider B', 'only-b');
  await sendMessage(page, '第二条');
  await waitTurnDone(page);
  const added = rpcLog().slice(before);
  expect(added.some((e) => e.method === 'thread/resume')).toBe(false);
  const turn2 = turnStarts().at(-1);
  expect(turn2.params.model).toBe('only-b');
  expect(turn2.params).not.toHaveProperty('modelProvider');
});

test('MODEL-PROVIDER-03 历史线程换 provider：取消不发送，确认先恢复再发送，刷新跟随线程', async ({ page, request }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await openThreadByTitle(page, '测试会话');
  try {
    await expect(modelLabel(page)).toHaveText('Provider A · shared');
    await sendMessage(page, '第一轮历史');
    await waitTurnDone(page);

    await pickModel(page, 'Provider B', 'shared');
    const before = rpcLog().length;
    await sendMessage(page, '切换后消息');
    await expect(page.locator('#dialog')).toBeVisible();
    await expect(page.locator('#dialog-text')).toContainText('上下文将发送给');
    await expect(page.locator('#dialog-text')).toContainText('B');
    // 确认弹窗打开期间快捷键被挡住：新对话/重复发送不丢弹窗、线程不变、无 RPC。
    await page.keyboard.press('Meta+n');
    await page.keyboard.press('Meta+Enter');
    await expect(page.locator('#dialog')).toBeVisible();
    await expect(page.locator('#thread-title')).toHaveText('第一轮历史');
    expect(rpcLog().slice(before).some((e) => e.method === 'thread/resume' || e.method === 'turn/start')).toBe(false);
    await page.locator('#dialog-cancel').click();
    await expect(page.locator('#dialog')).toBeHidden();
    await expect(page.locator('#input')).toHaveValue('切换后消息');
    const afterCancel = rpcLog().slice(before);
    expect(afterCancel.some((e) => e.method === 'thread/resume' || e.method === 'turn/start')).toBe(false);

    // 刷新后选单回到线程实际保存的 A，而不是全局保存的 B。
    await page.reload();
    await waitBooted(page);
    await expect(modelLabel(page)).toHaveText('Provider A · shared');

    // 确认：先 resume（只带 threadId/model/modelProvider），成功后才 turn。
    await pickModel(page, 'Provider B', 'shared');
    const turnsBefore = turnStarts().length;
    await sendMessage(page, '切换后消息');
    await expect(page.locator('#dialog')).toBeVisible();
    await page.locator('#dialog-ok').click();
    await expect.poll(() => turnStarts().length).toBe(turnsBefore + 1);
    await waitTurnDone(page);
    const tail = rpcLog().filter((e) => e.method === 'thread/resume' || e.method === 'turn/start').slice(-2);
    expect(tail.map((e) => e.method)).toEqual(['thread/resume', 'turn/start']);
    expect(tail[0].params).toEqual({ threadId: 't1', model: 'shared', modelProvider: 'B' });
    expect(tail[1].params).not.toHaveProperty('modelProvider');
    await expect(modelLabel(page)).toHaveText('Provider B · shared');

    // 再刷新：线程 provider 已记录为 B。
    await page.reload();
    await waitBooted(page);
    await expect(modelLabel(page)).toHaveText('Provider B · shared');
  } finally {
    // 自动标题会把 t1 改名；恢复种子标题，避免影响后续用例（SWITCH-01）。
    await apiPost(request, '/api/threads/rename', { threadId: 't1', name: '测试会话' });
  }
});

test('MODEL-PROVIDER-04 恢复失败不发送、不新建线程，草稿保留', async ({ page }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await newChat(page);
  await sendMessage(page, '失败场景历史');
  await waitTurnDone(page);
  const startsBefore = rpcLog().filter((e) => e.method === 'thread/start').length;
  const turnsBefore = turnStarts().length;

  await pickModel(page, 'Provider B', 'shared');
  writeControl('fake-resume-error', '1');
  try {
    await sendMessage(page, '恢复失败草稿');
    await expect(page.locator('#dialog')).toBeVisible();
    await page.locator('#dialog-ok').click();
    await expect(page.locator('#error-banner')).toBeVisible();
    await expect(page.locator('#input')).toHaveValue('恢复失败草稿');
    expect(turnStarts().length).toBe(turnsBefore);
    expect(rpcLog().filter((e) => e.method === 'thread/start').length).toBe(startsBefore);
    const resumes = rpcLog().filter((e) => e.method === 'thread/resume');
    expect(resumes.at(-1).params.modelProvider).toBe('B');
  } finally {
    writeControl('fake-resume-error', '');
  }
});

test('MODEL-PROVIDER-05 无 provider 的旧线程：不动选择沿用旧协议，显式选 A 也先恢复', async ({ page, request }) => {
  setScenario('plain', 0.05);
  await openApp(page);
  await openThreadByTitle(page, '第二个会话');
  try {
    await expect(modelLabel(page)).toHaveText('provider 未确认 · shared');

    // 不显式选择：直接 turn，不带 provider 恢复。
    const before = rpcLog().length;
    await sendMessage(page, '旧线程第一轮');
    await waitTurnDone(page);
    const added = rpcLog().slice(before);
    expect(added.some((e) => e.method === 'thread/resume' && e.params.modelProvider)).toBe(false);
    expect(turnStarts().at(-1).params).not.toHaveProperty('modelProvider');

    // 明确选 A/shared（即使等于配置基线）：有历史先确认，再按 A 恢复。
    await pickModel(page, 'Provider A', 'shared');
    const turnsBefore = turnStarts().length;
    await sendMessage(page, '显式选择 A');
    await expect(page.locator('#dialog')).toBeVisible();
    await expect(page.locator('#dialog-text')).toContainText('A');
    await page.locator('#dialog-ok').click();
    await expect.poll(() => turnStarts().length).toBe(turnsBefore + 1);
    await waitTurnDone(page);
    const tail = rpcLog().filter((e) => e.method === 'thread/resume' || e.method === 'turn/start').slice(-2);
    expect(tail.map((e) => e.method)).toEqual(['thread/resume', 'turn/start']);
    expect(tail[0].params).toEqual({ threadId: 't2', model: 'shared', modelProvider: 'A' });
    await expect(modelLabel(page)).toHaveText('Provider A · shared');
  } finally {
    await apiPost(request, '/api/threads/rename', { threadId: 't2', name: '第二个会话' });
  }
});
