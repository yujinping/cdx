import test from 'node:test';
import assert from 'node:assert/strict';

import {
  itemRole,
  activityGroups,
  activitySummary,
  latestStep,
  activeItem,
  elapsedMs,
  activityLiveText,
} from './activity.js';

const mapOf = (items) => new Map(items.map((it) => [it.id, it]));
const ids = (groups) => groups.map((g) => g.itemIds);

test('用户消息与最终答复是 focus，commentary 是 process', () => {
  assert.equal(itemRole({ type: 'userMessage' }), 'focus');
  assert.equal(itemRole({ type: 'agentMessage', phase: 'final' }), 'focus');
  assert.equal(itemRole({ type: 'agentMessage', phase: 'commentary', text: '进展' }), 'process');
  assert.equal(itemRole({ type: 'agentMessage', phase: 'partialAnswer', text: '进展' }), 'process');
  assert.equal(itemRole({ type: 'agentMessage', phase: 'commentary', text: '  ' }), 'skip');
  assert.equal(itemRole({ type: 'systemError' }), 'focus');
  assert.equal(itemRole({ type: 'systemNote' }), 'focus');
  assert.equal(itemRole({ type: 'contextCompaction' }), 'focus');
});

test('思考、命令、文件、工具、搜索、团队、计划都是 process', () => {
  for (const type of [
    'reasoning', 'commandExecution', 'fileChange', 'imageGeneration', 'mcpToolCall',
    'dynamicToolCall', 'webSearch', 'team', 'plan', 'imageView', 'ImageView', 'unknownThing',
  ]) {
    assert.equal(itemRole({ type, summaryText: 'x', text: 'x', status: 'completed' }), 'process', type);
  }
});

test('连续过程合成一组，focus 条目切组', () => {
  const items = [
    { id: 'u1', type: 'userMessage' },
    { id: 'r1', type: 'reasoning', summaryText: '想' },
    { id: 'c1', type: 'commandExecution', status: 'completed' },
    { id: 'a1', type: 'agentMessage', phase: 'final', text: '结论' },
    { id: 'r2', type: 'reasoning', summaryText: '再想' },
    { id: 'c2', type: 'commandExecution', status: 'completed' },
  ];
  const groups = activityGroups(items.map((it) => it.id), mapOf(items));
  assert.deepEqual(ids(groups), [['r1', 'c1'], ['r2', 'c2']]);
  assert.equal(groups[0].key, 'act:r1');
});

test('空 reasoning 与空 plan 被跳过，不建组不计数', () => {
  const items = [
    { id: 'r0', type: 'reasoning', summaryText: '  ', contentText: '' },
    { id: 'p0', type: 'plan', text: '' },
    { id: 'c1', type: 'commandExecution', status: 'completed' },
  ];
  const groups = activityGroups(items.map((it) => it.id), mapOf(items));
  assert.deepEqual(ids(groups), [['c1']]);
  assert.deepEqual(activitySummary(items).counts, { command: 1 });
});

test('流式追加不改变组 key', () => {
  const items = [
    { id: 'r1', type: 'reasoning', summaryText: '想' },
    { id: 'c1', type: 'commandExecution', status: 'inProgress' },
  ];
  const before = activityGroups(['r1'], mapOf(items));
  const after = activityGroups(['r1', 'c1'], mapOf(items));
  assert.equal(before[0].key, after[0].key);
  assert.equal(after[0].key, 'act:r1');
});

test('摘要计数：文件按改动数、图片算 1 个文件', () => {
  const items = [
    { id: 'r1', type: 'reasoning', summaryText: '想' },
    { id: 'a1', type: 'agentMessage', phase: 'commentary', text: '进展' },
    { id: 'c1', type: 'commandExecution', status: 'completed' },
    { id: 'c2', type: 'commandExecution', status: 'completed' },
    { id: 'f1', type: 'fileChange', status: 'completed', changes: [{ path: 'a' }, { path: 'b' }, { path: 'c' }] },
    { id: 'i1', type: 'imageGeneration' },
    { id: 't1', type: 'mcpToolCall', status: 'completed' },
    { id: 's1', type: 'webSearch' },
    { id: 'team1', type: 'team' },
    { id: 'p1', type: 'plan', text: '- 一' },
  ];
  const counts = activitySummary(items).counts;
  assert.equal(counts.reasoning, 1);
  assert.equal(counts.commentary, 1);
  assert.equal(counts.command, 2);
  assert.equal(counts.file, 4);
  assert.equal(counts.tool, 1);
  assert.equal(counts.search, 1);
  assert.equal(counts.team, 1);
  assert.equal(counts.plan, 1);
});

test('running 与 failed 判定', () => {
  const running = activitySummary([
    { id: 'c1', type: 'commandExecution', status: 'inProgress' },
    { id: 'c2', type: 'commandExecution', status: 'completed' },
  ]);
  assert.equal(running.running, true);
  assert.equal(running.failed, 0);
  const failed = activitySummary([
    { id: 'c1', type: 'commandExecution', status: 'failed' },
    { id: 'c2', type: 'commandExecution', status: 'declined' },
    { id: 'f1', type: 'fileChange', status: 'failed' },
  ]);
  assert.equal(failed.running, false);
  assert.equal(failed.failed, 3);
});

test('durationMs 优先累加，缺失时用起止跨度', () => {
  const sum = activitySummary([
    { id: 'c1', type: 'commandExecution', durationMs: 1200 },
    { id: 'c2', type: 'commandExecution', durationMs: 800 },
  ]);
  assert.equal(sum.durationMs, 2000);
  const span = activitySummary([
    { id: 'c1', type: 'commandExecution', startedAtMs: 1000, completedAtMs: 4000 },
  ]);
  assert.equal(span.durationMs, 3000);
});

test('label 只列非零项，用时按秒/分显示，不足 1s 省略', () => {
  const s = activitySummary([
    { id: 'r1', type: 'reasoning', summaryText: '想' },
    { id: 'c1', type: 'commandExecution', durationMs: 52000 },
    { id: 'f1', type: 'fileChange', changes: [{ path: 'a' }, { path: 'b' }] },
  ]);
  assert.equal(s.label, '过程 · 思考 1 · 命令 1 · 文件 2 · 用时 52s');
  const quick = activitySummary([{ id: 'c1', type: 'commandExecution', durationMs: 400 }]);
  assert.equal(quick.label, '过程 · 命令 1');
});

test('latestStep 覆盖命令、文件、工具、搜索、团队与 commentary', () => {
  assert.equal(latestStep([{ type: 'commandExecution', command: 'go test ./...' }]), '运行测试');
  assert.equal(latestStep([{ type: 'commandExecution', command: 'git status' }]), '查看 Git 状态');
  assert.equal(latestStep([{ type: 'commandExecution', commandActions: [{ type: 'read', path: 'a/b.js' }] }]), '读取 b.js');
  assert.equal(latestStep([{ type: 'fileChange', changes: [{ path: 'a' }, { path: 'b' }, { path: 'c' }] }]), '写入 3 个文件');
  assert.equal(latestStep([{ type: 'mcpToolCall', tool: 'fetch' }]), '调用 fetch');
  assert.equal(latestStep([{ type: 'webSearch', query: 'codex' }]), '联网搜索：codex');
  assert.equal(latestStep([{ type: 'team' }]), '等待子智能体');
  assert.equal(latestStep([{ type: 'agentMessage', phase: 'commentary', text: '先看目录\n再改' }]), '先看目录');
  assert.equal(latestStep([{ type: 'reasoning', summaryText: '想', status: 'inProgress' }]), '思考中');
});

test('activeItem 取最后一条运行中条目，没有则 null', () => {
  const items = [
    { id: 'c1', type: 'commandExecution', status: 'completed' },
    { id: 'c2', type: 'commandExecution', status: 'inProgress' },
    { id: 'c3', type: 'commandExecution', status: 'completed' },
  ];
  assert.equal(activeItem(items)?.id, 'c2');
  assert.equal(activeItem([{ id: 'c1', type: 'commandExecution', status: 'completed' }]), null);
});

test('elapsedMs 随 now 增长，缺 startedAtMs 时退回回合起点', () => {
  assert.equal(elapsedMs([{ startedAtMs: 1000 }], 61000, null), 60000);
  assert.equal(elapsedMs([{ startedAtMs: 0 }], 11000, 5000), 6000);
  assert.equal(elapsedMs([], 9000, null), 0);
});

test('activityLiveText：运行中 / 无输出超 10s / 思考中', () => {
  const running = activityLiveText({
    running: true, active: { type: 'commandExecution', command: 'go test' }, elapsedMs: 7000, hasOutput: true,
  });
  assert.equal(running, '运行中：运行测试 · 0:07');
  const silent = activityLiveText({
    running: true, active: { type: 'commandExecution', command: 'go build' }, elapsedMs: 92000, hasOutput: false,
  });
  assert.equal(silent, '已运行 1:32 · 暂无输出');
  const thinking = activityLiveText({ running: true, active: null, elapsedMs: 12000, hasOutput: false });
  assert.equal(thinking, '思考中… · 0:12');
  assert.equal(activityLiveText({ running: false }), '');
});
