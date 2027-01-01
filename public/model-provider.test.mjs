import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { CdxModelPair } from './modelpair.js';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function between(source, start, end) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `缺少 ${start}`);
  const tail = source.indexOf(end, at + start.length);
  assert.ok(tail > at, `缺少 ${end}`);
  return source.slice(at, tail);
}

const MODELS = [
  { source: 'base', sourceLabel: 'base', provider: 'A', providerLabel: '百炼', value: 'shared', label: 'shared', description: 'A 的共享模型' },
  { source: 'base', sourceLabel: 'base', provider: 'A', providerLabel: '百炼', value: 'only-a', label: 'only-a' },
  { source: 'base', sourceLabel: 'base', provider: 'B', providerLabel: '本地网关', value: 'shared', label: 'shared' },
  { source: 'base', sourceLabel: 'base', provider: 'B', providerLabel: '本地网关', value: 'only-b', label: 'only-b' },
];

const PROFILE_MODELS = [
  { source: 'wb2api', sourceLabel: 'wb2api', provider: 'A', providerLabel: '百炼', value: 'shared', label: 'shared', description: 'profile 的共享模型' },
  { source: 'wb2api', sourceLabel: 'wb2api', provider: 'A', providerLabel: '百炼', value: 'wb-only', label: 'wb-only' },
];

const SOURCED_MODELS = MODELS.concat(PROFILE_MODELS);

const groupOf = (groups, provider, source = '') => groups.find(
  (g) => (g.provider || '') === provider && (g.source || '') === source,
);

function fakeLS(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    get: (k, d) => (map.has(k) ? map.get(k) : d),
    set: (k, v) => map.set(k, v),
    del: (k) => map.delete(k),
    dump: () => Object.fromEntries(map),
  };
}

function fakeDropdown() {
  const calls = { groups: [], options: [] };
  return {
    calls,
    setGroups(groups, preferred) { calls.groups.push({ groups, preferred }); },
    setOptions(options, preferred) { calls.options.push({ options, preferred }); },
    setValue() {},
  };
}

/* 从 app.js 提取模型三元组相关的纯逻辑块，注入 fake dropdown / LS / state 运行。 */
async function loadModelBlock(state, ls) {
  const js = await read('app.js');
  const block = between(js, 'function modelCatalog(', 'const EFFORT_LABELS');
  return new Function(
    'state', 'LS', 'CdxModelPair',
    `${block}; return { modelCatalog, setModelChoice, buildModelSelect, currentModel, providerDisplayName };`,
  )(state, ls, CdxModelPair);
}

test('模型三元组键：pairOf 带 source，key 可逆，相等要求来源也相同', () => {
  assert.deepEqual(
    CdxModelPair.pairOf({ source: 's1', provider: 'A', value: 'shared' }),
    { source: 's1', provider: 'A', model: 'shared' },
  );
  assert.deepEqual(CdxModelPair.pairOf({ provider: 'A', model: 'shared' }), { source: '', provider: 'A', model: 'shared' });
  assert.equal(CdxModelPair.key({ source: 's1', provider: 'a/b', model: 'c' }), JSON.stringify(['s1', 'a/b', 'c']));
  assert.notEqual(
    CdxModelPair.key({ source: 's1', provider: 'a/b', model: 'c' }),
    CdxModelPair.key({ source: 's2', provider: 'a/b', model: 'c' }),
  );
  assert.notEqual(
    CdxModelPair.key({ source: 's', provider: 'a/b', model: 'c' }),
    CdxModelPair.key({ source: 's', provider: 'a', model: 'b/c' }),
  );
  assert.notEqual(
    CdxModelPair.key({ source: 's', provider: 'a","b', model: 'c' }),
    CdxModelPair.key({ source: 's', provider: 'a', model: 'b","c' }),
  );
  assert.equal(
    CdxModelPair.key({ source: 'base', provider: 'A', model: 'shared' }),
    CdxModelPair.key({ source: 'base', provider: 'A', value: 'shared' }),
  );
  assert.ok(CdxModelPair.same({ source: 'base', provider: 'A', model: 'shared' }, { source: 'base', provider: 'A', value: 'shared' }));
  assert.ok(!CdxModelPair.same({ source: 'base', provider: 'A', model: 'shared' }, { source: 'wb2api', provider: 'A', model: 'shared' }));
  assert.ok(!CdxModelPair.same({ source: 'base', provider: 'A', model: 'shared' }, { source: 'base', provider: 'B', model: 'shared' }));
  assert.ok(!CdxModelPair.same(null, null));
});

test('两个 provider 的同名模型分组不相合，并标记当前叶子', () => {
  const groups = CdxModelPair.group(MODELS, { source: 'base', provider: 'B', model: 'shared' });
  assert.equal(groups.length, 2);
  const groupA = groupOf(groups, 'A', 'base');
  const groupB = groupOf(groups, 'B', 'base');
  assert.ok(groupA && groupB);
  assert.notEqual(groupA.value, groupB.value);
  assert.deepEqual(groups.map((g) => g.label), ['百炼', '本地网关']);
  assert.deepEqual(groupA.options.map((o) => o.model), ['shared', 'only-a']);
  assert.deepEqual(groupB.options.map((o) => o.model), ['shared', 'only-b']);
  const leafA = groupA.options.find((o) => o.model === 'shared');
  const leafB = groupB.options.find((o) => o.model === 'shared');
  assert.notEqual(leafA.value, leafB.value);
  assert.equal(leafA.selected, false);
  assert.equal(leafB.selected, true);
  assert.equal(leafB.provider, 'B');
  assert.equal(leafB.source, 'base');
  assert.equal(leafB.value, CdxModelPair.key({ source: 'base', provider: 'B', model: 'shared' }));
});

test('两个来源的同一 provider 不合并，组标签用来源名消歧，同名模型跨来源各自保留', () => {
  const groups = CdxModelPair.group(SOURCED_MODELS, { source: 'wb2api', provider: 'A', model: 'shared' });
  const baseA = groupOf(groups, 'A', 'base');
  const wbA = groupOf(groups, 'A', 'wb2api');
  const baseB = groupOf(groups, 'B', 'base');
  assert.ok(baseA && wbA && baseB);
  assert.equal(groups.length, 3);
  assert.notEqual(baseA.value, wbA.value);
  assert.notEqual(baseA.value, baseB.value);
  assert.equal(baseA.label, '百炼（base）');
  assert.equal(wbA.label, '百炼（wb2api）');
  assert.equal(baseB.label, '本地网关');
  // 每个组只列自己来源、自己 provider 的叶子；同名模型跨来源保留。
  assert.deepEqual(baseA.options.map((o) => o.model), ['shared', 'only-a']);
  assert.deepEqual(wbA.options.map((o) => o.model), ['shared', 'wb-only']);
  assert.equal(baseA.options.some((o) => o.source === 'wb2api'), false);
  assert.equal(wbA.options.some((o) => o.source === 'base'), false);
  const baseLeaf = baseA.options.find((o) => o.model === 'shared');
  const wbLeaf = wbA.options.find((o) => o.model === 'shared');
  assert.notEqual(baseLeaf.value, wbLeaf.value);
  assert.equal(baseLeaf.selected, false);
  assert.equal(wbLeaf.selected, true);
  assert.equal(wbLeaf.value, CdxModelPair.key({ source: 'wb2api', provider: 'A', model: 'shared' }));
  assert.equal(baseLeaf.providerDisplay, '百炼 · base');
  assert.equal(wbLeaf.providerDisplay, '百炼 · wb2api');
});

test('provider 显示名重名时组标签同时显示来源名；来源缺失时退回 provider ID', () => {
  const models = [
    { source: 'base', sourceLabel: 'base', provider: 'A', providerLabel: '同名', value: 'm1', label: 'm1' },
    { source: 'profile', provider: 'A', providerLabel: '同名', value: 'm2', label: 'm2' },
    { provider: 'B', providerLabel: '另一个', value: 'm3', label: 'm3' },
    { provider: 'C', providerLabel: '另一个', value: 'm4', label: 'm4' },
  ];
  const groups = CdxModelPair.group(models, null);
  const base = groups.find((g) => g.source === 'base');
  const profile = groups.find((g) => g.source === 'profile');
  assert.equal(base.label, '同名（base）');
  assert.equal(profile.label, '同名（profile）', '没有 sourceLabel 时用 source');
  const groupB = groups.find((g) => g.provider === 'B');
  const groupC = groups.find((g) => g.provider === 'C');
  assert.equal(groupB.label, '另一个（B）');
  assert.equal(groupC.label, '另一个（C）');
});

test('disabled 模型保留原因并标记不可选', () => {
  const models = [
    { source: 'wb2api', sourceLabel: 'wb2api', provider: 'A', providerLabel: '百炼', value: 'glm', label: 'glm', disabled: true, disabledReason: '模型目录无效', description: '目录说明' },
    { source: 'base', sourceLabel: 'base', provider: 'B', providerLabel: '本地网关', value: 'ok', label: 'ok' },
  ];
  const groups = CdxModelPair.group(models, { source: 'wb2api', provider: 'A', model: 'glm' });
  const bad = groups.find((g) => g.source === 'wb2api').options[0];
  assert.equal(bad.disabled, true);
  assert.equal(bad.disabledReason, '模型目录无效');
  assert.equal(bad.desc, '模型目录无效');
  assert.equal(bad.selected, true);
  const good = groups.find((g) => g.source === 'base').options[0];
  assert.equal(good.disabled, false);
  assert.equal(good.desc, '');
});

test('迁移不把旧模型分给非 fallback provider', () => {
  const fallback = { source: 'base', provider: 'A', model: 'd' };
  const onlyB = [{ source: 'base', sourceLabel: 'base', provider: 'B', providerLabel: 'B', value: 'm', label: 'm' }];
  assert.deepEqual(CdxModelPair.migrate(null, 'm', onlyB, fallback), fallback);
  // fallback provider 下唯一同名项才接收旧值。
  assert.deepEqual(
    CdxModelPair.migrate(null, 'shared', MODELS, { source: 'base', provider: 'A', model: 'only-a' }),
    { source: 'base', provider: 'A', model: 'shared' },
  );
  // 旧模型字符串在 fallback provider 下跨来源多命中：拒绝并回退 fallback。
  assert.deepEqual(
    CdxModelPair.migrate(null, 'shared', SOURCED_MODELS, { source: 'base', provider: 'A', model: 'only-a' }),
    { source: 'base', provider: 'A', model: 'only-a' },
  );
  // 命中项来源写入返回值：fallback provider 下唯一命中 profile 来源。
  assert.deepEqual(
    CdxModelPair.migrate(null, 'shared', [PROFILE_MODELS[0]], { source: 'base', provider: 'A', model: 'only-a' }),
    { source: 'wb2api', provider: 'A', model: 'shared' },
  );
});

test('旧保存值 {provider, model} 只在跨来源唯一命中时迁移，多命中回退', () => {
  const fallback = { source: 'base', provider: 'A', model: 'only-a' };
  // 单来源唯一命中：补上命中项 source。
  assert.deepEqual(
    CdxModelPair.migrate({ provider: 'B', model: 'shared' }, '', MODELS, fallback),
    { source: 'base', provider: 'B', model: 'shared' },
  );
  // 跨来源多命中：不猜测，回退 fallback。
  assert.deepEqual(
    CdxModelPair.migrate({ provider: 'A', model: 'shared' }, '', SOURCED_MODELS, fallback),
    fallback,
  );
  // 三元组精确匹配各自来源。
  assert.deepEqual(
    CdxModelPair.migrate({ source: 'wb2api', provider: 'A', model: 'shared' }, '', SOURCED_MODELS, fallback),
    { source: 'wb2api', provider: 'A', model: 'shared' },
  );
  // 带来源但来源已失效：不得换到别的来源。
  assert.deepEqual(
    CdxModelPair.migrate({ source: 'gone', provider: 'A', model: 'shared' }, '', SOURCED_MODELS, fallback),
    fallback,
  );
});

test('保存的模型对仍有效时原样恢复，目录失效回到 fallback', () => {
  const fallback = { source: 'base', provider: 'A', model: 'only-a' };
  assert.deepEqual(
    CdxModelPair.migrate({ source: 'wb2api', provider: 'A', model: 'shared' }, '', SOURCED_MODELS, fallback),
    { source: 'wb2api', provider: 'A', model: 'shared' },
  );
  assert.deepEqual(
    CdxModelPair.migrate({ source: 'gone', provider: 'x', model: 'x' }, '', SOURCED_MODELS, fallback),
    fallback,
  );
  // 没有保存值时优先 config 的 (source, provider, model)，其次 isDefault，再第一项。
  assert.deepEqual(CdxModelPair.migrate(null, '', SOURCED_MODELS, fallback), fallback);
  assert.deepEqual(
    CdxModelPair.migrate(null, '', MODELS, { source: '', provider: 'A', model: '' }),
    { source: 'base', provider: 'A', model: 'shared' },
  );
  const withDefault = MODELS.map((m) => ({ ...m, isDefault: m.provider === 'B' && m.value === 'only-b' }));
  assert.deepEqual(
    CdxModelPair.migrate(null, '', withDefault, { source: '', provider: 'A', model: '' }),
    { source: 'base', provider: 'B', model: 'only-b' },
  );
});

test('查询命中两项返回两项，不自行取第一项；可按来源及来源显示名检索', () => {
  const hits = CdxModelPair.matches('shared', MODELS);
  assert.equal(hits.length, 2);
  assert.deepEqual(hits.map((m) => m.provider), ['A', 'B']);
  const scoped = CdxModelPair.matches('本地网关 shared', MODELS);
  assert.equal(scoped.length, 1);
  assert.equal(scoped[0].provider, 'B');
  const byLabel = CdxModelPair.matches('百炼 shared', MODELS);
  assert.equal(byLabel.length, 1);
  assert.equal(byLabel[0].provider, 'A');
  const bySource = CdxModelPair.matches('wb2api', SOURCED_MODELS);
  assert.equal(bySource.length, 2);
  assert.ok(bySource.every((m) => m.source === 'wb2api'));
  const bySourceModel = CdxModelPair.matches('wb2api shared', SOURCED_MODELS);
  assert.equal(bySourceModel.length, 1);
  assert.equal(bySourceModel[0].source, 'wb2api');
  assert.deepEqual(CdxModelPair.matches('', SOURCED_MODELS), []);
});

/* createDropdown 的分组行为：fake DOM 只够驱动菜单渲染与点击。 */
async function loadCreateDropdown() {
  const js = await read('app.js');
  const block = between(js, 'function createDropdown(', 'function modelCatalog(');
  const classList = { add() {}, remove() {}, toggle() {}, contains: () => false };
  const menuHandlers = {};
  const trigger = {
    disabled: false, title: '',
    setAttribute() {}, focus() {},
    addEventListener() {},
    getBoundingClientRect: () => ({ top: 300, left: 0, right: 120 }),
  };
  const menu = {
    hidden: true, style: {}, innerHTML: '',
    addEventListener: (type, fn) => { menuHandlers[type] = fn; },
    getBoundingClientRect: () => ({ left: 0, right: 200 }),
  };
  const labelEl = { textContent: '', classList };
  const host = {
    classList, dataset: {}, innerHTML: '',
    addEventListener() {}, closest: () => null, contains: () => false,
  };
  const $ = (sel) => {
    if (sel === '.dd-trigger') return trigger;
    if (sel === '.dd-menu') return menu;
    if (sel === '.dd-label') return labelEl;
    return null;
  };
  const document = { addEventListener() {}, documentElement: { clientWidth: 800 } };
  const window = { innerWidth: 800 };
  const createDropdown = new Function(
    '$', '$$', 'esc', 'document', 'window', 'ddSeq',
    `${block}; return createDropdown;`,
  )($, () => [], (s) => String(s), document, window, 0);
  const clickRow = (i) => {
    const event = {
      stopped: false,
      stopPropagation() { this.stopped = true; },
      target: { closest: (sel) => (sel === '.dd-item' ? { dataset: { i: String(i) } } : null) },
    };
    menuHandlers.click(event);
    return event;
  };
  return { createDropdown, host, menu, labelEl, clickRow };
}

test('provider 一级点击只展开，不调用 onSelect；叶子点击返回完整 option', async () => {
  const { createDropdown, host, menu, clickRow } = await loadCreateDropdown();
  const picked = [];
  const dd = createDropdown(host, { title: '模型', onSelect: (v, opt) => picked.push({ v, opt }) });
  assert.equal(typeof dd.setGroups, 'function');
  const selectedKey = CdxModelPair.key({ source: 'base', provider: 'A', model: 'shared' });
  const groups = CdxModelPair.group(MODELS, { source: 'base', provider: 'A', model: 'shared' });
  dd.setGroups(groups, selectedKey);
  assert.match(menu.innerHTML, /dd-group/);
  // 当前叶子所在的 A 已展开：rows = [A, shared, only-a, B]。
  assert.equal(clickRow(0).stopped, true, '菜单内点击须阻断冒泡，避免重渲染后被当成外部点击收起'); // 收起 A
  clickRow(1); // 展开 B（此时 rows = [A, B]）
  assert.equal(picked.length, 0, 'provider 点击不得提交选择');
  assert.equal(dd.value, selectedKey);
  // rows = [A, B, shared(B), only-b(B)]
  clickRow(2);
  assert.equal(picked.length, 1);
  assert.equal(picked[0].opt.provider, 'B');
  assert.equal(picked[0].opt.source, 'base');
  assert.equal(picked[0].opt.model, 'shared');
  assert.equal(picked[0].v, CdxModelPair.key({ source: 'base', provider: 'B', model: 'shared' }));
  assert.equal(dd.value, picked[0].v);
});

test('disabled 叶子显示原因且点击不提交选择', async () => {
  const { createDropdown, host, menu, clickRow } = await loadCreateDropdown();
  const picked = [];
  const dd = createDropdown(host, { title: '模型', onSelect: (v, opt) => picked.push({ v, opt }) });
  const models = [
    { source: 'wb2api', sourceLabel: 'wb2api', provider: 'A', providerLabel: '百炼', value: 'bad', label: 'bad', disabled: true, disabledReason: '模型目录无效' },
    { source: 'base', sourceLabel: 'base', provider: 'B', providerLabel: '本地网关', value: 'ok', label: 'ok' },
  ];
  const okKey = CdxModelPair.key({ source: 'base', provider: 'B', model: 'ok' });
  dd.setGroups(CdxModelPair.group(models, { source: 'base', provider: 'B', model: 'ok' }), okKey);
  // rows = [A, B, ok(B)]，展开 A 后 rows = [A, bad, B, ok]。
  clickRow(0);
  assert.match(menu.innerHTML, /模型目录无效/);
  assert.match(menu.innerHTML, /disabled/);
  clickRow(1);
  assert.equal(picked.length, 0, 'disabled 项不得提交选择');
  assert.equal(dd.value, okKey);
});

test('buildModelSelect 按三元组迁移保存值并驱动分组菜单', async () => {
  const dd = fakeDropdown();
  const state = { models: SOURCED_MODELS, sessionModel: null, modelChoice: null, ddModel: dd };
  const ls = fakeLS({ modelSelection: { source: 'wb2api', provider: 'A', model: 'shared' } });
  const { buildModelSelect, currentModel } = await loadModelBlock(state, ls);
  buildModelSelect({ models: SOURCED_MODELS, provider: 'A', defaultModel: 'only-a', defaultSource: 'base' });
  assert.deepEqual(state.modelChoice, { source: 'wb2api', provider: 'A', model: 'shared' });
  const last = dd.calls.groups.at(-1);
  assert.equal(last.preferred, CdxModelPair.key({ source: 'wb2api', provider: 'A', model: 'shared' }));
  assert.equal(last.groups.length, 3);
  assert.deepEqual(ls.get('modelSelection', null), { source: 'wb2api', provider: 'A', model: 'shared' });
  assert.equal(currentModel().source, 'wb2api');
  assert.equal(currentModel().provider, 'A');
  assert.equal(currentModel().value, 'shared');
});

test('Bootstrap 默认选择带 defaultSource；旧值歧义时回退默认配置', async () => {
  const dd = fakeDropdown();
  const state = { models: SOURCED_MODELS, sessionModel: null, modelChoice: null, ddModel: dd };
  const ls = fakeLS({ modelSelection: { provider: 'A', model: 'shared' } });
  const { buildModelSelect } = await loadModelBlock(state, ls);
  buildModelSelect({ provider: 'A', defaultModel: 'only-a', defaultSource: 'base' });
  assert.deepEqual(state.modelChoice, { source: 'base', provider: 'A', model: 'only-a' });
  assert.deepEqual(ls.get('modelSelection', null), { source: 'base', provider: 'A', model: 'only-a' });
});

test('旧 model 键只在 fallback provider 下唯一时迁移', async () => {
  const dd = fakeDropdown();
  const state = { models: MODELS, sessionModel: null, modelChoice: null, ddModel: dd };
  const ls = fakeLS({ model: 'shared' });
  const { buildModelSelect } = await loadModelBlock(state, ls);
  buildModelSelect({ models: MODELS, provider: 'A', defaultModel: 'only-a', defaultSource: 'base' });
  assert.deepEqual(state.modelChoice, { source: 'base', provider: 'A', model: 'shared' });
});

async function loadResume(state, ls) {
  const js = await read('app.js');
  const block = between(js, 'function modelCatalog(', 'const EFFORT_LABELS');
  const resume = between(js, 'function applyResumeSettings(', '// 导出、统计');
  return new Function(
    'state', 'LS', 'CdxModelPair', 'setCwd', 'expandAncestors',
    'presetFromPolicy', 'defaultPermissionOf', 'buildEffortOptions', 'appliedPermission',
    `${block}${resume}; return applyResumeSettings;`,
  )(
    state, ls, CdxModelPair,
    () => {}, () => {},
    () => 'workspace-write', () => 'workspace-write', () => {}, null,
  );
}

test('线程返回的未知模型对生成「来自该会话」选项，且不重复加入', async () => {
  const dd = fakeDropdown();
  const state = {
    models: SOURCED_MODELS, sessionModel: null, modelChoice: null, ddModel: dd,
    ddPerm: { setValue() {} }, ddEffort: { setValue() {} }, expanded: {}, settings: {},
  };
  const ls = fakeLS();
  const applyResumeSettings = await loadResume(state, ls);
  applyResumeSettings({ model: 'ghost', modelProvider: 'B' }, null);
  assert.deepEqual(state.modelChoice, { source: '', provider: 'B', model: 'ghost' });
  assert.equal(state.threadSource, '');
  const last = dd.calls.groups.at(-1);
  assert.equal(last.preferred, CdxModelPair.key({ source: '', provider: 'B', model: 'ghost' }));
  const groupB = groupOf(last.groups, 'B', '');
  const ghost = groupB.options.filter((o) => o.model === 'ghost');
  assert.equal(ghost.length, 1);
  assert.match(ghost[0].desc, /来自该会话/);
  // 目录里已有的模型对不重复加入（唯一来源时补回来源）。
  applyResumeSettings({ model: 'only-b', modelProvider: 'B' }, null);
  assert.deepEqual(state.modelChoice, { source: 'base', provider: 'B', model: 'only-b' });
  assert.equal(state.threadSource, 'base');
  const again = dd.calls.groups.at(-1);
  const baseB = groupOf(again.groups, 'B', 'base');
  assert.equal(baseB.options.filter((o) => o.model === 'only-b').length, 1);
  assert.ok(!baseB.options.some((o) => o.desc && o.desc.includes('来自该会话') && o.model === 'only-b'));
});

test('线程模型跨来源同名时保留「来自该会话」临时项且来源未确认', async () => {
  const dd = fakeDropdown();
  const state = {
    models: SOURCED_MODELS, sessionModel: null, modelChoice: null, ddModel: dd,
    ddPerm: { setValue() {} }, ddEffort: { setValue() {} }, expanded: {}, settings: {},
  };
  const ls = fakeLS();
  const applyResumeSettings = await loadResume(state, ls);
  applyResumeSettings({ model: 'shared', modelProvider: 'A' }, null);
  assert.deepEqual(state.modelChoice, { source: '', provider: 'A', model: 'shared' });
  assert.equal(state.threadSource, '');
  const last = dd.calls.groups.at(-1);
  const temp = groupOf(last.groups, 'A', '');
  assert.ok(temp, '来源不唯一时应有「来自该会话」临时组');
  const leaf = temp.options.find((o) => o.model === 'shared');
  assert.match(leaf.desc, /来自该会话/);
});

test('线程缺 provider 时保留「provider 未确认」，不从模型名推断', async () => {
  const dd = fakeDropdown();
  const state = {
    models: MODELS, sessionModel: null, modelChoice: null, ddModel: dd,
    ddPerm: { setValue() {} }, ddEffort: { setValue() {} }, expanded: {}, settings: {},
  };
  const ls = fakeLS();
  const applyResumeSettings = await loadResume(state, ls);
  applyResumeSettings({ model: 'shared' }, null);
  assert.deepEqual(state.modelChoice, { source: '', provider: '', model: 'shared' });
  assert.equal(state.threadSource, '');
  const last = dd.calls.groups.at(-1);
  assert.equal(last.preferred, CdxModelPair.key({ source: '', provider: '', model: 'shared' }));
  const unconfirmed = groupOf(last.groups, '', '');
  assert.ok(unconfirmed, '应有 provider 未确认分组');
  assert.match(unconfirmed.label, /provider 未确认/);
  const leaf = unconfirmed.options.find((o) => o.model === 'shared');
  assert.match(leaf.desc, /来自该会话/);
  assert.match(leaf.desc, /provider 未确认/);
  // 不得把同名目录项标成当前选择。
  const groupA = groupOf(last.groups, 'A', 'base');
  assert.ok(groupA.options.every((o) => !o.selected));
});

async function loadSlash(state, ls, toasts) {
  const js = await read('app.js');
  const block = between(js, 'function modelCatalog(', 'const EFFORT_LABELS');
  const slash = between(js, 'async function handleSlash(', 'async function send()');
  const noop = () => {};
  return new Function(
    'state', 'LS', 'CdxModelPair', 'SLASH_COMMANDS', 'toast', 'buildEffortOptions', 'warnCacheBreak',
    'newThread', 'stop', 'confirmCompactCost', 'api', 'addSystemNote', 'exportThread',
    `${block}${slash}; return handleSlash;`,
  )(
    state, ls, CdxModelPair,
    new Set(['/new', '/stop', '/compact', '/model', '/status', '/export', '/help']),
    (msg) => toasts.push(msg), noop, noop,
    noop, noop, async () => false, async () => ({ ok: false }), noop, noop,
  );
}

test('/model 多命中只列候选不改选择，带 provider 或来源名唯一命中时切换', async () => {
  const dd = fakeDropdown();
  const state = {
    models: SOURCED_MODELS, sessionModel: null,
    modelChoice: { source: 'base', provider: 'A', model: 'only-a' }, ddModel: dd,
  };
  const ls = fakeLS();
  const toasts = [];
  const handleSlash = await loadSlash(state, ls, toasts);
  assert.equal(await handleSlash('/model shared'), true);
  assert.deepEqual(state.modelChoice, { source: 'base', provider: 'A', model: 'only-a' }, '歧义时不得改选择');
  const ambiguous = toasts.at(-1);
  assert.match(ambiguous, /百炼 · base/);
  assert.match(ambiguous, /百炼 · wb2api/);
  assert.match(ambiguous, /本地网关/);
  assert.equal(await handleSlash('/model 本地网关 shared'), true);
  assert.deepEqual(state.modelChoice, { source: 'base', provider: 'B', model: 'shared' });
  assert.deepEqual(ls.get('modelSelection', null), { source: 'base', provider: 'B', model: 'shared' });
  assert.equal(await handleSlash('/model wb2api shared'), true);
  assert.deepEqual(state.modelChoice, { source: 'wb2api', provider: 'A', model: 'shared' });
  assert.deepEqual(ls.get('modelSelection', null), { source: 'wb2api', provider: 'A', model: 'shared' });
  assert.match(toasts.at(-1), /百炼 · wb2api/);
  assert.equal(await handleSlash('/model nope'), true);
  assert.match(toasts.at(-1), /没找到模型/);
  assert.deepEqual(state.modelChoice, { source: 'wb2api', provider: 'A', model: 'shared' });
});

test('脚本接线：modelpair 在 app.js 前加载，发送仍只带模型名', async () => {
  const [html, js, css] = await Promise.all([read('index.html'), read('app.js'), read('style.css')]);
  const pairAt = html.indexOf('modelpair.js');
  const appAt = html.indexOf('./app.js');
  assert.ok(pairAt >= 0 && appAt > pairAt, 'modelpair.js 必须在 app.js 之前加载');
  assert.match(js, /from '\.\/modelpair\.js'/);
  assert.ok(!js.includes("LS.set('model',"), '不得再写旧的 model 键');
  const startTurn = between(js, 'async function startTurn(', 'function maybeSendQueued(');
  assert.match(startTurn, /model: state\.modelChoice\?\.model \|\| undefined/);
  assert.ok(!startTurn.includes('state.ddModel.value'), '发送不得把模型对键当模型名发出');
  const startCall = between(startTurn, "rpc('thread/start'", 'const thread = res.thread');
  const resumeCall = between(startTurn, "rpc('thread/resume'", 'if ((res?.modelProvider');
  assert.match(startCall, /modelSelection/, 'thread/start 顶层须带 modelSelection');
  assert.match(resumeCall, /modelSelection/, 'thread/resume 顶层须带 modelSelection');
  assert.ok(!startCall.includes('source:'), 'source 不得进入 thread/start params');
  assert.ok(!resumeCall.includes('source:'), 'source 不得进入 thread/resume params');
  assert.match(css, /\.dd-group/);
});

/* ---------------- 发送决定、切换确认、恢复与重试元数据 ---------------- */

function sendState(overrides = {}) {
  return {
    models: SOURCED_MODELS, sessionModel: null, modelChoice: { source: 'base', provider: 'A', model: 'shared' },
    modelExplicit: false, threadProvider: '', threadSource: '', threadId: null,
    ddModel: fakeDropdown(), ddPerm: { value: 'workspace-write' }, ddEffort: { value: '' },
    cwd: '/tmp', historyTurns: [], items: new Map(), order: [], images: [], queue: [],
    running: false, turnStartedAt: 0, turnId: null, turnUsage: null, nearBottom: false,
    expanded: {}, title: '', boot: { provider: 'A', defaultModel: 'shared', defaultSource: 'base' }, settings: {},
    ...overrides,
  };
}

function fakeRpc(script = {}) {
  const calls = [];
  const fn = async (method, params, timeoutMs, opts = {}) => {
    calls.push({ method, params, opts });
    if (script.fail?.[method]) throw new Error(script.fail[method]);
    if (method === 'thread/start') {
      return { thread: { id: 'new-t', cwd: '/tmp' }, model: params.model, modelProvider: params.modelProvider };
    }
    if (method === 'thread/resume') {
      return { thread: { id: params.threadId }, model: params.model, modelProvider: params.modelProvider };
    }
    if (method === 'turn/start') return { turn: { id: 'turn-1' } };
    return {};
  };
  return { fn, calls };
}

async function loadSend(state, ls, rpcFn, confirmAnswer = true) {
  const js = await read('app.js');
  const models = between(js, 'function modelCatalog(', 'const EFFORT_LABELS');
  const send = between(js, 'function sendDecision(', 'function maybeSendQueued(');
  const input = { value: '' };
  const confirms = [];
  const errors = [];
  const env = {
    state, LS: ls, CdxModelPair, rpc: rpcFn,
    appConfirm: async (opts) => {
      confirms.push(opts);
      return typeof confirmAnswer === 'function' ? confirmAnswer(opts) : confirmAnswer;
    },
    $: (sel) => (sel === '#input' ? input : null),
    autosize() {}, paintAttachments() {}, updateSendEnabled() {},
    scheduleActivityLayout() {}, beginTurnUsage() {}, paintBranch() {},
    scrollToBottom() {}, broadcast() {}, updateStatus() {},
    permissionPreset: (v) => ({ approval: 'never', sandbox: 'danger-full-access', value: v }),
    sandboxPolicy: () => ({ type: 'dangerFullAccess' }),
    normalizeCwd: (p) => p || undefined,
    loadArtifactTurns() {}, titleFromQuestion: (t) => t,
    upsertThread() {}, metaOf: () => ({}),
    paintHeader() {}, schedulePaintWorkspaces() {},
    api: async () => ({ ok: true }),
    buildInput: (text) => [{ type: 'text', text }],
    readGitSnapshot: async () => null,
    hideErrorBanner() {}, loadThreads: async () => {},
    finishTurnUsage() {},
    reportOperationError: (err) => { errors.push(err.message); return err; },
    threadKey: () => state.threadId || 'new:/tmp',
  };
  const made = new Function(
    'env',
    `const { ${Object.keys(env).join(', ')} } = env; let pendingArtifactBaseline = null; ${models}${send}; return { sendDecision, startTurn, providerDisplayName };`,
  )(env);
  return { ...made, input, confirms, errors };
}

const MSG = { text: '草稿文本', images: [], skills: [] };

test('rpc 把 modelSelection 放 cdx body 顶层，params 原样、signal 仍表取消', async () => {
  const js = await read('app.js');
  const block = between(js, 'async function rpc(', 'async function respond(');
  const bodies = [];
  const api = async (path, body, opts) => { bodies.push({ path, body, opts }); return { ok: true, result: {} }; };
  const rpc = new Function('api', `${block}; return rpc;`)(api);
  const signal = {};
  await rpc('turn/start', { threadId: 't' }, 5000, { modelSelection: { source: 'wb2api', provider: 'B', model: 'shared' }, signal });
  assert.equal(bodies[0].path, '/api/rpc');
  assert.equal(bodies[0].body.method, 'turn/start');
  assert.deepEqual(bodies[0].body.params, { threadId: 't' });
  assert.deepEqual(bodies[0].body.modelSelection, { source: 'wb2api', provider: 'B', model: 'shared' });
  assert.equal(bodies[0].opts.signal, signal);
  await rpc('thread/list', {});
  assert.ok(!('modelSelection' in bodies[1].body), '无选择时不得出现 modelSelection 键');
});

test('A 的 shared 与 B 的 shared 各启动一次正确 provider', async () => {
  const state = sendState();
  const { fn, calls } = fakeRpc();
  const { startTurn } = await loadSend(state, fakeLS(), fn);
  state.modelChoice = { source: 'base', provider: 'A', model: 'shared' };
  await startTurn(MSG);
  state.threadId = null;
  state.threadProvider = '';
  state.threadSource = '';
  state.modelChoice = { source: 'base', provider: 'B', model: 'shared' };
  await startTurn(MSG);
  const starts = calls.filter((c) => c.method === 'thread/start');
  assert.deepEqual(starts.map((c) => c.params.modelProvider), ['A', 'B']);
  assert.deepEqual(starts.map((c) => c.params.model), ['shared', 'shared']);
  assert.deepEqual(starts.map((c) => c.opts.modelSelection), [
    { source: 'base', provider: 'A', model: 'shared' },
    { source: 'base', provider: 'B', model: 'shared' },
  ]);
  assert.ok(starts.every((c) => !('source' in c.params)));
});

test('同 provider 跨来源的新线程仍按来源创建，并记录 threadSource', async () => {
  const state = sendState({ modelChoice: { source: 'base', provider: 'A', model: 'shared' } });
  const { fn, calls } = fakeRpc();
  const { startTurn } = await loadSend(state, fakeLS(), fn);
  await startTurn(MSG);
  state.threadId = null;
  state.threadProvider = '';
  state.threadSource = '';
  state.modelChoice = { source: 'wb2api', provider: 'A', model: 'shared' };
  await startTurn(MSG);
  const starts = calls.filter((c) => c.method === 'thread/start');
  assert.deepEqual(starts.map((c) => c.params.modelProvider), ['A', 'A']);
  assert.deepEqual(starts.map((c) => c.opts.modelSelection), [
    { source: 'base', provider: 'A', model: 'shared' },
    { source: 'wb2api', provider: 'A', model: 'shared' },
  ]);
  assert.equal(state.threadSource, 'wb2api');
});

test('新线程：thread/start 与 turn 顶层都带 modelSelection，params 不含来源', async () => {
  const selection = { source: 'wb2api', provider: 'A', model: 'shared' };
  const state = sendState({ modelChoice: selection });
  const { fn, calls } = fakeRpc();
  const { startTurn } = await loadSend(state, fakeLS(), fn);
  await startTurn(MSG);
  assert.deepEqual(calls.map((c) => c.method), ['thread/start', 'turn/start']);
  assert.deepEqual(calls[0].opts.modelSelection, selection);
  assert.ok(!('modelSelection' in calls[0].params));
  assert.ok(!('source' in calls[0].params));
  const turn = calls[1];
  assert.equal(turn.params.model, 'shared');
  assert.ok(!('modelProvider' in turn.params), 'turn/start params 不得带 provider');
  assert.ok(!('modelSelection' in turn.params), 'modelSelection 不得进 params');
  assert.ok(!('source' in turn.params), 'source 不得进 params');
  assert.deepEqual(turn.opts.modelSelection, selection);
  assert.equal(state.threadProvider, 'A', '新线程完成时记录 thread/start 的 provider');
  assert.equal(state.threadSource, 'wb2api', '新线程完成时记录 thread/start 的来源');
});

test('同来源同 provider 换模型不发 resume', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'B', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'base', provider: 'B', model: 'only-b' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn, confirms } = await loadSend(state, fakeLS(), fn);
  await startTurn(MSG);
  assert.deepEqual(calls.map((c) => c.method), ['turn/start']);
  assert.equal(confirms.length, 0);
  assert.equal(calls[0].params.model, 'only-b');
  assert.deepEqual(calls[0].opts.modelSelection, { source: 'base', provider: 'B', model: 'only-b' });
  assert.equal(state.threadSource, 'base');
});

test('A 的历史线程选 B 后取消：没有 resume/turn，草稿仍在', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'A', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'base', provider: 'B', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn, input, confirms } = await loadSend(state, fakeLS(), fn, false);
  await startTurn(MSG);
  assert.equal(confirms.length, 1);
  assert.match(confirms[0].text, /上下文将发送给/);
  assert.match(confirms[0].text, /本地网关/);
  assert.equal(calls.length, 0, '取消后不得发任何 RPC');
  assert.equal(input.value, MSG.text, '取消后草稿回填输入框');
  assert.equal(state.running, false);
  assert.equal(state.threadProvider, 'A');
  assert.equal(state.threadSource, 'base');
});

test('同 provider 跨来源也进入同一确认流程，文案显示来源名；取消不动线程', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'A', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'wb2api', provider: 'A', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn, input, confirms } = await loadSend(state, fakeLS(), fn, false);
  await startTurn(MSG);
  assert.equal(confirms.length, 1, '来源变化即使 provider 相同也要确认');
  assert.match(confirms[0].text, /上下文将发送给/);
  assert.match(confirms[0].text, /百炼/);
  assert.match(confirms[0].text, /wb2api/);
  assert.equal(calls.length, 0, '取消后不得发任何 RPC');
  assert.equal(input.value, MSG.text);
  assert.equal(state.threadProvider, 'A');
  assert.equal(state.threadSource, 'base');
});

test('确认后按 resume→turn 顺序，resume 顶层带来源但 params 只含 threadId/model/modelProvider', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'A', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'wb2api', provider: 'A', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn } = await loadSend(state, fakeLS(), fn, true);
  await startTurn(MSG);
  assert.deepEqual(calls.map((c) => c.method), ['thread/resume', 'turn/start']);
  assert.deepEqual(calls[0].params, { threadId: 't1', model: 'shared', modelProvider: 'A' });
  assert.deepEqual(calls[0].opts.modelSelection, { source: 'wb2api', provider: 'A', model: 'shared' });
  assert.equal(state.threadProvider, 'A', 'HTTP 成功后线程 provider 才改成目标值');
  assert.equal(state.threadSource, 'wb2api', 'HTTP 成功后线程来源才改成目标值');
  assert.deepEqual(state.modelChoice, { source: 'wb2api', provider: 'A', model: 'shared' }, 'resume 响应不得改回用户选择');
});

test('resume 失败不发 turn，草稿仍在，线程 provider/source 不变', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'A', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'wb2api', provider: 'A', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc({ fail: { 'thread/resume': 'fake resume 拒绝' } });
  const { startTurn, input, errors } = await loadSend(state, fakeLS(), fn, true);
  await startTurn(MSG);
  assert.deepEqual(calls.map((c) => c.method), ['thread/resume']);
  assert.equal(state.threadSource, 'base');
  assert.equal(state.threadProvider, 'A');
  assert.equal(input.value, MSG.text, '恢复失败不动草稿');
  assert.equal(state.running, false);
  assert.ok(errors.some((m) => m.includes('fake resume 拒绝')));
});

test('无 provider 的旧线程明确选 A 也会先确认并恢复', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: '', threadSource: '', modelExplicit: true,
    modelChoice: { source: 'base', provider: 'A', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn, confirms } = await loadSend(state, fakeLS(), fn, true);
  await startTurn(MSG);
  assert.equal(confirms.length, 1, '旧 provider 无法核实时同样先确认');
  assert.deepEqual(calls.map((c) => c.method), ['thread/resume', 'turn/start']);
  assert.deepEqual(calls[0].params, { threadId: 't1', model: 'shared', modelProvider: 'A' });
  assert.deepEqual(calls[0].opts.modelSelection, { source: 'base', provider: 'A', model: 'shared' });
  assert.equal(state.threadSource, 'base');
});

test('旧线程未显式选择时沿用旧协议：不 resume、不带 modelSelection', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: '', threadSource: '', modelExplicit: false,
    modelChoice: { source: '', provider: '', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn, confirms } = await loadSend(state, fakeLS(), fn);
  await startTurn(MSG);
  assert.deepEqual(calls.map((c) => c.method), ['turn/start']);
  assert.equal(confirms.length, 0);
  assert.equal(calls[0].opts.modelSelection, undefined);
});

test('线程切换不残留也不重复会话临时模型对', async () => {
  const dd = fakeDropdown();
  const state = {
    models: SOURCED_MODELS, sessionModel: null, modelChoice: null, ddModel: dd,
    ddPerm: { setValue() {} }, ddEffort: { setValue() {} }, expanded: {}, settings: {},
    boot: { provider: 'A', defaultModel: 'shared', defaultSource: 'base' },
  };
  const ls = fakeLS();
  const applyResumeSettings = await loadResume(state, ls);
  applyResumeSettings({ model: 'ghost', modelProvider: 'B' }, null);
  assert.equal(state.sessionModel.value, 'ghost');
  // 切到目录内模型的线程：ghost 不残留。
  applyResumeSettings({ model: 'only-a', modelProvider: 'A' }, null);
  const mid = dd.calls.groups.at(-1);
  assert.ok(!mid.groups.some((g) => g.options.some((o) => o.model === 'ghost')), '别的线程不残留 ghost');
  // 切回 ghost 线程：恰好一行。
  applyResumeSettings({ model: 'ghost', modelProvider: 'B' }, null);
  const back = dd.calls.groups.at(-1);
  const ghosts = back.groups.flatMap((g) => g.options.filter((o) => o.model === 'ghost'));
  assert.equal(ghosts.length, 1);
  // 恢复结果缺模型（空线程走 thread/read）：临时项清掉，选择回到目录。
  applyResumeSettings({}, null);
  assert.equal(state.sessionModel, null);
  assert.ok(SOURCED_MODELS.some((m) => CdxModelPair.same(m, state.modelChoice)), '选择不得停留在已清除的临时对');
});

test('接线：发送走唯一决定，删除客户端 threadId-only 重试分支', async () => {
  const js = await read('app.js');
  const startTurn = between(js, 'async function startTurn(', 'function maybeSendQueued(');
  assert.match(startTurn, /sendDecision\(/);
  assert.match(startTurn, /modelSelection/);
  assert.match(startTurn, /switchConfirmActive/);
  assert.match(startTurn, /decision\.threadId/);
  assert.ok(!startTurn.includes("rpc('thread/resume', { threadId: state.threadId })"), '不得保留 threadId-only 重试');
  const newThread = between(js, 'function newThread(', '/* ---------------------------------------------- 键盘切换与会话内搜索 */');
  assert.match(newThread, /state\.sessionModel = null/);
  assert.match(newThread, /state\.threadProvider = ''/);
  assert.match(newThread, /state\.threadSource = ''/);
  assert.match(newThread, /state\.modelExplicit = false/);
});

test('确认期间线程被切换：旧决定作废，不发任何 RPC，草稿回填', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'A', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'base', provider: 'B', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn, input } = await loadSend(state, fakeLS(), fn, () => {
    state.threadId = 't9';
    return true;
  });
  await startTurn(MSG);
  assert.equal(calls.length, 0, '捕获的线程已变化，不得按旧决定发送');
  assert.equal(input.value, MSG.text);
  assert.equal(state.running, false);
});

test('确认期间选择被改变（含仅来源变化）：旧决定作废，不发任何 RPC', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'A', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'base', provider: 'B', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  const { startTurn, input } = await loadSend(state, fakeLS(), fn, () => {
    state.modelChoice = { source: 'wb2api', provider: 'B', model: 'shared' };
    return true;
  });
  await startTurn(MSG);
  assert.equal(calls.length, 0);
  assert.equal(input.value, MSG.text);
});

test('确认弹窗打开时第二次发送被挡住，不替换弹窗、不丢草稿', async () => {
  const state = sendState({
    threadId: 't1', threadProvider: 'A', threadSource: 'base', modelExplicit: true,
    modelChoice: { source: 'base', provider: 'B', model: 'shared' }, historyTurns: [{ id: 'h1' }],
  });
  const { fn, calls } = fakeRpc();
  let resolveConfirm;
  const gate = new Promise((resolve) => { resolveConfirm = resolve; });
  const { startTurn, input, confirms } = await loadSend(state, fakeLS(), fn, () => gate);
  const first = startTurn(MSG);
  await Promise.resolve();
  await startTurn({ text: '第二条', images: [], skills: [] });
  assert.equal(confirms.length, 1, '第二次发送不得再开/替换确认弹窗');
  assert.equal(calls.length, 0, '确认未落定前不得发 RPC');
  assert.equal(input.value, '第二条', '被挡下的消息回填草稿');
  resolveConfirm(true);
  await first;
  assert.deepEqual(calls.map((c) => c.method), ['thread/resume', 'turn/start']);
  assert.deepEqual(calls[0].params, { threadId: 't1', model: 'shared', modelProvider: 'B' });
});

test('菜单副行只提示看图能力：未知不冒充支持，工具能力不逐项罗列', () => {
  const groups = CdxModelPair.group([
    { source: 'managed:a', provider: 'p', providerLabel: 'A', value: 'vision', label: 'Vision', description: '看图',
      visionInput: 'supported', functionTools: 'supported', customTools: 'unsupported' },
    { source: 'managed:a', provider: 'p', providerLabel: 'A', value: 'text', label: 'Text',
      visionInput: 'unknown', functionTools: 'supported', customTools: 'supported' },
  ], null);
  assert.equal(groups[0].options[0].desc, '看图 · 支持图片');
  assert.equal(groups[0].options[1].desc, '');
});

test('MODEL-LOGIN-01 不可用的托管来源在组内给出登录动作', () => {
  const groups = CdxModelPair.group([
    {
      value: '', label: 'WorkBuddy', provider: 'cdx_modelgw_workbuddy', providerLabel: 'WorkBuddy',
      source: 'managed:workbuddy', sourceLabel: 'WorkBuddy',
      disabled: true, disabledReason: '账号凭据不可用', loginSupported: true, instance: 'workbuddy',
    },
  ], null);
  assert.equal(groups.length, 1);
  const login = groups[0].options.find((o) => o.action === 'login');
  assert.ok(login, '登录动作缺失');
  assert.equal(login.instance, 'workbuddy');
  assert.match(login.label, /登录 WorkBuddy/);
  assert.equal(login.disabled, undefined);

  const healthy = CdxModelPair.group([
    {
      value: 'glm-5.3-flash', label: 'GLM-5.3-Flash', provider: 'cdx_modelgw_workbuddy', providerLabel: 'WorkBuddy',
      source: 'managed:workbuddy', sourceLabel: 'WorkBuddy', loginSupported: true, instance: 'workbuddy',
    },
  ], null);
  assert.equal(healthy[0].options.some((o) => o.action === 'login'), false);
});
