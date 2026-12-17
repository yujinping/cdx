import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('team 状态位于输入框上方，并在分支行的右侧统计区', async () => {
  const html = await read('index.html');
  assert.equal((html.match(/id="stat-team"/g) || []).length, 1);

  const barStart = html.indexOf('<div id="branch-bar"');
  const queueStart = html.indexOf('<div id="queue"', barStart);
  assert.ok(barStart >= 0 && queueStart > barStart);
  const bar = html.slice(barStart, queueStart);
  const spacer = bar.indexOf('class="branch-spacer"');
  const team = bar.indexOf('id="stat-team"');
  const turns = bar.indexOf('id="stat-turns"');
  const usage = bar.indexOf('id="stat-usage"');
  assert.ok(spacer >= 0 && spacer < team && team < turns && turns < usage);

  const hintStart = html.indexOf('<div class="hint"');
  assert.ok(hintStart > queueStart);
  assert.doesNotMatch(html.slice(hintStart), /id="stat-team"/);
});

test('只有活动 team 时也能撑起分支行，结束时恢复收起', async () => {
  const [js, css] = await Promise.all([read('app.js'), read('style.css')]);
  const start = js.indexOf('function updateMetaRow()');
  const end = js.indexOf('function paintWorkspacePick()', start);
  assert.ok(start >= 0 && end > start);

  const elements = new Map([
    ['#dd-workspace', { hidden: true }],
    ['#ws-ro', { hidden: true }],
    ['#stat-turns', { hidden: true }],
    ['#stat-usage', { hidden: true }],
    ['#stat-team', { hidden: false }],
  ]);
  const bar = { hidden: false, querySelector: (selector) => elements.get(selector) || null };
  const updateMetaRow = new Function(
    '$', 'state', 'branchState',
    `${js.slice(start, end)}; return updateMetaRow;`,
  )(
    (selector) => selector === '#branch-bar' ? bar : null,
    { cwd: '/tmp/non-git' },
    { repo: false },
  );

  updateMetaRow();
  assert.equal(bar.hidden, false);
  elements.get('#stat-team').hidden = true;
  updateMetaRow();
  assert.equal(bar.hidden, true);
  assert.match(css, /\.branch-bar \.stat-team\s*\{[^}]*flex:\s*none/);
});

test('team 显示英文文案并在显隐变化时刷新元信息行', async () => {
  const js = await read('app.js');
  const start = js.indexOf('function activeTeamCount()');
  const end = js.indexOf('\n\n/* ---', start);
  assert.ok(start >= 0 && end > start);

  const members = new Map([
    ['a', { status: 'running' }],
    ['b', { status: 'pendingInit' }],
  ]);
  const state = {
    turnId: 'turn-1',
    items: new Map([['team-1', { type: 'team', turnId: 'turn-1', members }]]),
  };
  const text = { textContent: '' };
  const el = {
    hidden: true,
    title: '',
    querySelector: (selector) => selector === '.stat-text' ? text : null,
  };
  let refreshes = 0;
  const paintTeamStat = new Function(
    '$', 'state', 'updateMetaRow',
    `${js.slice(start, end)}; return paintTeamStat;`,
  )(
    (selector) => selector === '#stat-team' ? el : null,
    state,
    () => { refreshes += 1; },
  );

  paintTeamStat();
  assert.equal(el.hidden, false);
  assert.equal(text.textContent, 'team ×2');
  assert.equal(refreshes, 1);

  for (const member of members.values()) member.status = 'completed';
  paintTeamStat();
  assert.equal(el.hidden, true);
  assert.equal(refreshes, 2);
});
