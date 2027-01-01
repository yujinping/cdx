// 模型来源（profile）：隔离的 CODEX_HOME 同时写入基础 config.toml 与
// <name>.config.toml，各自显式声明 model_catalog_json。菜单按来源列出各自的
// provider 与模型；选 profile 的模型新建 thread 时只把该来源的模型层交给
// app-server（不带走 profile 的 hooks / MCP / 沙箱设置）；已有 thread 切回基础
// 来源、或换到同 provider 的另一份 profile 时先确认，取消不发请求，确认后
// resume 带目标来源的模型层。
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {
  test, expect, STATE_DIR, setScenario, openApp, newChat, sendMessage, waitTurnDone, apiGet,
} from './helpers.mjs';

const CODEX_HOME = process.env.CODEX_HOME || '';
const FIXTURE_FILES = [
  'config.toml',
  'wb2api.config.toml',
  'deepseek.config.toml',
  'e2e-base-catalog.json',
  'e2e-wb2api-catalog.json',
  'e2e-deepseek-catalog.json',
];

function rpcLog() {
  try {
    return fs.readFileSync(path.join(STATE_DIR, 'fake-rpc.jsonl'), 'utf8')
      .split('\n').filter(Boolean).map((line) => JSON.parse(line));
  } catch {
    return [];
  }
}

const modelLabel = (page) => page.locator('#dd-model .dd-label');

/* 夹具只写 run-web.sh 提供的隔离 CODEX_HOME，绝不写真实的 ~/.codex。 */
function isolatedCodexHome() {
  if (!CODEX_HOME) throw new Error('E2E 需要隔离的 CODEX_HOME（请通过 bash e2e/run-web.sh 运行）');
  if (path.resolve(CODEX_HOME) === path.resolve(os.homedir(), '.codex')) {
    throw new Error('拒绝写入真实 ~/.codex，请通过 e2e/run-web.sh 提供隔离 CODEX_HOME');
  }
  return CODEX_HOME;
}

function removeFixture() {
  if (!CODEX_HOME) return;
  for (const name of FIXTURE_FILES) {
    fs.rmSync(path.join(isolatedCodexHome(), name), { force: true });
  }
}

function writeCatalog(file, models) {
  const filePath = path.join(isolatedCodexHome(), file);
  fs.writeFileSync(filePath, JSON.stringify({
    models: models.map((m) => ({
      slug: m.slug,
      display_name: m.displayName,
      description: m.description,
      default_reasoning_level: 'high',
      supported_reasoning_levels: [{ effort: 'high' }],
      visibility: 'list',
    })),
  }, null, 2) + '\n');
  return filePath;
}

function writeConfigSource(file, opts) {
  const lines = [
    `model = ${JSON.stringify(opts.model)}`,
    `model_provider = ${JSON.stringify(opts.provider)}`,
    `model_catalog_json = ${JSON.stringify(opts.catalogPath)}`,
  ];
  if (opts.extraTopLevel) lines.push(opts.extraTopLevel);
  lines.push('', `[model_providers.${opts.provider}]`,
    `name = ${JSON.stringify(opts.providerName)}`,
    `env_key = ${JSON.stringify(opts.envKey)}`);
  if (opts.extraTables) lines.push('', opts.extraTables);
  fs.writeFileSync(path.join(isolatedCodexHome(), file), lines.join('\n') + '\n');
}

/* 基础配置 1 个模型，wb2api profile 1 个不同模型，各自一份目录文件。
   sameProvider 时再加一份 deepseek profile，声明与 wb2api 相同的 provider ID。 */
function writeProfileFixture({ sameProvider = false } = {}) {
  const baseCatalog = writeCatalog('e2e-base-catalog.json', [
    { slug: 'shared', displayName: 'shared', description: '基础来源目录' },
  ]);
  const wb2apiCatalog = writeCatalog('e2e-wb2api-catalog.json', [
    { slug: 'wb2api-model', displayName: 'wb2api-model', description: 'wb2api 来源目录' },
  ]);
  writeConfigSource('config.toml', {
    model: 'shared', provider: 'A', catalogPath: baseCatalog,
    providerName: 'Provider A', envKey: 'FAKE_A_KEY',
  });
  writeConfigSource('wb2api.config.toml', {
    model: 'wb2api-model', provider: 'wb2api', catalogPath: wb2apiCatalog,
    providerName: 'WB2API', envKey: 'FAKE_WB2API_KEY',
    extraTopLevel: 'sandbox_mode = "danger-full-access"',
    extraTables: '[hooks]\nbefore_turn = "echo should-not-leak"\n\n[mcp_servers.demo]\ncommand = "echo should-not-leak"',
  });
  if (!sameProvider) return { baseCatalog, wb2apiCatalog };
  const deepseekCatalog = writeCatalog('e2e-deepseek-catalog.json', [
    { slug: 'deepseek-model', displayName: 'deepseek-model', description: 'deepseek 来源目录' },
  ]);
  writeConfigSource('deepseek.config.toml', {
    model: 'deepseek-model', provider: 'wb2api', catalogPath: deepseekCatalog,
    providerName: 'WB2API', envKey: 'FAKE_DEEPSEEK_KEY',
  });
  return { baseCatalog, wb2apiCatalog, deepseekCatalog };
}

/** 打开模型菜单，收起已展开的组，展开目标组后点它的模型叶子。 */
async function pickModel(page, groupLabel, model) {
  await page.locator('#dd-model .dd-trigger').click();
  const menu = page.locator('#dd-model .dd-menu');
  await expect(menu).toBeVisible();
  while (await menu.locator('.dd-group[aria-expanded="true"]').count()) {
    await menu.locator('.dd-group[aria-expanded="true"]').first().click();
  }
  await menu.locator('.dd-group', { hasText: groupLabel }).click();
  await menu.locator('.dd-leaf', { hasText: model }).first().click();
  await expect(menu).toBeHidden();
}

const MODEL_LAYER_KEYS = ['model', 'model_catalog_json', 'model_provider', 'model_providers'];

const turnStarts = () => rpcLog().filter((e) => e.method === 'turn/start');

test.afterEach(() => {
  removeFixture();
});

test('MODEL-PROFILE-01 基础与 profile 各自目录进入菜单，选 wb2api 新建 thread 带其模型层', async ({ page, request }) => {
  setScenario('plain', 0.05);
  const { baseCatalog, wb2apiCatalog } = writeProfileFixture();
  await openApp(page);
  await newChat(page);
  await expect(modelLabel(page)).toHaveText('Provider A · shared');

  // 基础与 profile 两个来源的 provider 各自带自己的目录：当前 base 组先展开。
  await page.locator('#dd-model .dd-trigger').click();
  const menu = page.locator('#dd-model .dd-menu');
  await expect(menu).toBeVisible();
  await expect(menu.locator('.dd-group .dd-item-label')).toHaveText(['Provider A', 'WB2API']);
  await expect(menu.locator('.dd-leaf .dd-item-label')).toHaveText(['shared']);
  await menu.locator('.dd-group', { hasText: 'WB2API' }).click();
  // 两个目录不串用：base 只有 shared，wb2api 只有自己的 wb2api-model。
  await expect(menu.locator('.dd-leaf .dd-item-label')).toHaveText(['shared', 'wb2api-model']);
  await menu.locator('.dd-leaf', { hasText: 'wb2api-model' }).click();
  await expect(menu).toBeHidden();
  await expect(modelLabel(page)).toHaveText('WB2API · wb2api-model');

  // 选 profile 的模型新建 thread：顶层 modelProvider=wb2api，config 只含该来源模型层。
  await sendMessage(page, 'wb2api 第一条');
  await waitTurnDone(page);
  const start = rpcLog().filter((e) => e.method === 'thread/start').at(-1);
  expect(start.params.model).toBe('wb2api-model');
  expect(start.params.modelProvider).toBe('wb2api');
  expect(Object.keys(start.params.config).sort()).toEqual(MODEL_LAYER_KEYS);
  expect(start.params.config.model).toBe('wb2api-model');
  expect(start.params.config.model_provider).toBe('wb2api');
  expect(start.params.config.model_catalog_json).toBe(wb2apiCatalog);
  expect(Object.keys(start.params.config.model_providers)).toEqual(['wb2api']);
  expect(start.params.config.model_providers.wb2api.env_key).toBe('FAKE_WB2API_KEY');
  // profile 里的 hooks / MCP / 沙箱等其它设置不得随模型层进入 thread。
  for (const key of ['hooks', 'mcp_servers', 'sandbox_mode']) {
    expect(start.params.config).not.toHaveProperty(key);
  }
  // fake 只按收到的 config/参数记录：thread 顶层 modelProvider 与 config.model_providers 都记下了。
  const listed = await apiGet(request, '/api/threads');
  const created = listed.data.find((t) => t.modelProvider === 'wb2api');
  expect(created.model).toBe('wb2api-model');
  expect(created.modelProviders).toEqual(['wb2api']);
  // 凭据只通过后端到 app-server 的 stdin JSON-RPC 发送，不进入 HTTP 响应。
  const boot = JSON.stringify(await apiGet(request, '/api/bootstrap'));
  expect(boot).not.toContain('FAKE_WB2API_KEY');
  expect(boot).not.toContain('FAKE_A_KEY');
  expect(boot).not.toContain(wb2apiCatalog);
  expect(boot).not.toContain(baseCatalog);

  // 已有 thread 切回基础来源：先确认，取消时没有任何 resume / thread/start / turn。
  await pickModel(page, 'Provider A', 'shared');
  await expect(modelLabel(page)).toHaveText('Provider A · shared');
  const before = rpcLog().length;
  await sendMessage(page, '切回基础来源');
  await expect(page.locator('#dialog')).toBeVisible();
  await expect(page.locator('#dialog-text')).toContainText('上下文将发送给');
  await expect(page.locator('#dialog-text')).toContainText('Provider A');
  await page.locator('#dialog-cancel').click();
  await expect(page.locator('#dialog')).toBeHidden();
  await expect(page.locator('#input')).toHaveValue('切回基础来源');
  const afterCancel = rpcLog().slice(before);
  expect(afterCancel.some((e) => ['thread/resume', 'thread/start', 'turn/start'].includes(e.method))).toBe(false);

  // 确认后 resume（带目标来源模型层）成功才发送 turn。
  const turnsBefore = turnStarts().length;
  await sendMessage(page, '切回基础来源');
  await expect(page.locator('#dialog')).toBeVisible();
  await page.locator('#dialog-ok').click();
  await expect.poll(() => turnStarts().length).toBe(turnsBefore + 1);
  await waitTurnDone(page);
  const tail = rpcLog().filter((e) => e.method === 'thread/resume' || e.method === 'turn/start').slice(-2);
  expect(tail.map((e) => e.method)).toEqual(['thread/resume', 'turn/start']);
  const resume = tail[0].params;
  expect(resume.model).toBe('shared');
  expect(resume.modelProvider).toBe('A');
  expect(Object.keys(resume.config).sort()).toEqual(MODEL_LAYER_KEYS);
  expect(resume.config.model).toBe('shared');
  expect(resume.config.model_provider).toBe('A');
  expect(resume.config.model_catalog_json).toBe(baseCatalog);
  expect(Object.keys(resume.config.model_providers)).toEqual(['A']);
  expect(resume.config.model_providers.A.env_key).toBe('FAKE_A_KEY');
  expect(tail[1].params).not.toHaveProperty('modelProvider');
  expect(tail[1].params).not.toHaveProperty('source');
  await expect(modelLabel(page)).toHaveText('Provider A · shared');

  const after = await apiGet(request, '/api/threads');
  const restored = after.data.find((t) => t.id === created.id);
  expect(restored.modelProvider).toBe('A');
  expect(restored.model).toBe('shared');
  expect(restored.modelProviders).toEqual(['A']);
});

test('MODEL-PROFILE-02 同 provider 的两个 profile 不合并：用 profile 名消歧，换来源先确认再恢复', async ({ page, request }) => {
  setScenario('plain', 0.05);
  const { wb2apiCatalog, deepseekCatalog } = writeProfileFixture({ sameProvider: true });
  await openApp(page);
  await newChat(page);

  // 同 provider ID 的两个 profile 各自成组，组标签用 profile 名消歧。
  await page.locator('#dd-model .dd-trigger').click();
  const menu = page.locator('#dd-model .dd-menu');
  await expect(menu).toBeVisible();
  await expect(menu.locator('.dd-group .dd-item-label')).toHaveText([
    'Provider A', 'WB2API（deepseek）', 'WB2API（wb2api）',
  ]);
  while (await menu.locator('.dd-group[aria-expanded="true"]').count()) {
    await menu.locator('.dd-group[aria-expanded="true"]').first().click();
  }
  await menu.locator('.dd-group', { hasText: 'WB2API（deepseek）' }).click();
  await expect(menu.locator('.dd-leaf .dd-item-label')).toHaveText(['deepseek-model']);
  await menu.locator('.dd-group', { hasText: 'WB2API（deepseek）' }).click();
  await menu.locator('.dd-group', { hasText: 'WB2API（wb2api）' }).click();
  await expect(menu.locator('.dd-leaf .dd-item-label')).toHaveText(['wb2api-model']);
  await menu.locator('.dd-leaf', { hasText: 'wb2api-model' }).click();
  await expect(menu).toBeHidden();
  await expect(modelLabel(page)).toHaveText('WB2API · wb2api · wb2api-model');

  // 用 wb2api profile 新建 thread：带的是 wb2api profile 的目录与 provider 定义。
  await sendMessage(page, 'wb2api profile 第一条');
  await waitTurnDone(page);
  const start = rpcLog().filter((e) => e.method === 'thread/start').at(-1);
  expect(start.params.modelProvider).toBe('wb2api');
  expect(start.params.model).toBe('wb2api-model');
  expect(start.params.config.model_catalog_json).toBe(wb2apiCatalog);
  expect(start.params.config.model_providers.wb2api.env_key).toBe('FAKE_WB2API_KEY');
  const listed = await apiGet(request, '/api/threads');
  const created = listed.data.find((t) => t.model === 'wb2api-model' && t.modelProvider === 'wb2api');
  expect(created.modelProviders).toEqual(['wb2api']);

  // 换到同 provider 的另一份 profile：provider 相同但来源变了，也要先确认。
  await pickModel(page, 'WB2API（deepseek）', 'deepseek-model');
  await expect(modelLabel(page)).toHaveText('WB2API · deepseek · deepseek-model');
  const before = rpcLog().length;
  await sendMessage(page, '换到 deepseek profile');
  await expect(page.locator('#dialog')).toBeVisible();
  await expect(page.locator('#dialog-text')).toContainText('WB2API · deepseek');
  await page.locator('#dialog-cancel').click();
  await expect(page.locator('#dialog')).toBeHidden();
  const afterCancel = rpcLog().slice(before);
  expect(afterCancel.some((e) => ['thread/resume', 'thread/start', 'turn/start'].includes(e.method))).toBe(false);

  const turnsBefore = turnStarts().length;
  await sendMessage(page, '换到 deepseek profile');
  await expect(page.locator('#dialog')).toBeVisible();
  await page.locator('#dialog-ok').click();
  await expect.poll(() => turnStarts().length).toBe(turnsBefore + 1);
  await waitTurnDone(page);
  const tail = rpcLog().filter((e) => e.method === 'thread/resume' || e.method === 'turn/start').slice(-2);
  expect(tail.map((e) => e.method)).toEqual(['thread/resume', 'turn/start']);
  const resume = tail[0].params;
  expect(resume.modelProvider).toBe('wb2api');
  expect(resume.model).toBe('deepseek-model');
  expect(resume.config.model_catalog_json).toBe(deepseekCatalog);
  expect(Object.keys(resume.config.model_providers)).toEqual(['wb2api']);
  expect(resume.config.model_providers.wb2api.env_key).toBe('FAKE_DEEPSEEK_KEY');

  const after = await apiGet(request, '/api/threads');
  const restored = after.data.find((t) => t.id === created.id);
  expect(restored.modelProvider).toBe('wb2api');
  expect(restored.model).toBe('deepseek-model');
});
