import test from 'node:test';
import assert from 'node:assert/strict';

import {
  camel, normalizeAgentsStates, normalizeThreadItem, isTeamItem,
  agentDisplayName, agentDepth, toolMeta, statusClass, statusLabel,
  reduceActivity, reduceCollab, teamSummary, sortMembers, durationText,
  reasoningView, isCommentary,
  humanizeAgentPath, taskTitleOf, taskStatusOf, switchSummary, taskStateLabel,
  activeTabOf, tabMemberOf, restCount, aggregateState,
} from './team.js';

test('camel 统一 snake / Pascal / camel', () => {
  assert.equal(camel('spawn_agent'), 'spawnAgent');
  assert.equal(camel('SubAgentActivity'), 'subAgentActivity');
  assert.equal(camel('collabAgentToolCall'), 'collabAgentToolCall');
  assert.equal(camel('in_progress'), 'inProgress');
  assert.equal(camel(''), '');
  assert.equal(camel(undefined), '');
});

test('normalizeAgentsStates 兼容三种历史序列化', () => {
  const out = normalizeAgentsStates({
    a: 'pending_init',
    b: { status: 'running', message: null },
    c: { completed: '结果正文' },
    d: null,
  });
  assert.deepEqual(out.a, { status: 'pendingInit', message: null });
  assert.deepEqual(out.b, { status: 'running', message: null });
  assert.deepEqual(out.c, { status: 'completed', message: '结果正文' });
  assert.deepEqual(out.d, { status: 'pendingInit', message: null });
  assert.deepEqual(normalizeAgentsStates(null), {});
});

test('normalizeThreadItem 抹平核心记录（PascalCase + snake_case）', () => {
  const item = normalizeThreadItem({
    type: 'CollabAgentToolCall',
    id: 'call_1',
    tool: 'spawn_agent',
    status: 'in_progress',
    sender_thread_id: 't0',
    receiver_thread_ids: ['t1'],
    receiver_agents: [{ thread_id: 't1', agent_nickname: 'Leibniz' }],
    prompt: 'do it',
    model: 'm',
    reasoning_effort: 'high',
    agents_states: { t1: 'pending_init' },
    started_at_ms: 10,
    completed_at_ms: 20,
  });
  assert.equal(item.type, 'collabAgentToolCall');
  assert.equal(item.tool, 'spawnAgent');
  assert.equal(item.status, 'inProgress');
  assert.equal(item.senderThreadId, 't0');
  assert.deepEqual(item.receiverThreadIds, ['t1']);
  assert.equal(item.reasoningEffort, 'high');
  assert.equal(item.startedAtMs, 10);
  assert.equal(item.completedAtMs, 20);
  assert.deepEqual(item.agentsStates.t1, { status: 'pendingInit', message: null });
});

test('normalizeThreadItem 抹平 v2 camelCase', () => {
  const item = normalizeThreadItem({
    type: 'subAgentActivity',
    id: 'x',
    kind: 'started',
    agentThreadId: 't1',
    agentPath: '/root/a',
    model: 'm',
    reasoningEffort: 'high',
    startedAtMs: 5,
  });
  assert.equal(item.type, 'subAgentActivity');
  assert.equal(item.agentThreadId, 't1');
  assert.equal(item.agentPath, '/root/a');
  assert.equal(item.startedAtMs, 5);
});

test('isTeamItem 只认两类团队 item', () => {
  assert.equal(isTeamItem({ type: 'subAgentActivity' }), true);
  assert.equal(isTeamItem({ type: 'collabAgentToolCall' }), true);
  assert.equal(isTeamItem({ type: 'reasoning' }), false);
  assert.equal(isTeamItem(null), false);
});

test('成员命名：昵称 > 路径末段 > 线程短 id', () => {
  assert.equal(agentDisplayName({ nickname: 'Leibniz', agentPath: '/root/a', threadId: 'tttttttt' }), 'Leibniz');
  assert.equal(agentDisplayName({ agentPath: '/root/smoke_a', threadId: 'tttttttt' }), 'smoke_a');
  assert.equal(agentDisplayName({ agentPath: '', threadId: '0123456789' }), '01234567');
  assert.equal(agentDisplayName({}), '子智能体');
});

test('agentDepth 反映嵌套层级', () => {
  assert.equal(agentDepth('/root/a'), 0);
  assert.equal(agentDepth('/root/a/b'), 1);
  assert.equal(agentDepth('/root/a/b/c'), 2);
  assert.equal(agentDepth(''), 0);
});

test('toolMeta 覆盖 9 种协作工具与未知值', () => {
  const tools = ['spawnAgent', 'sendInput', 'resumeAgent', 'wait', 'closeAgent', 'sendMessage', 'followupTask', 'interruptAgent', 'listAgents'];
  for (const t of tools) {
    const meta = toolMeta(t);
    assert.ok(meta.label && meta.label !== '协作调用', `${t} 应有语义化标题`);
  }
  assert.equal(toolMeta('spawn_agent').label, '派生');
  assert.equal(toolMeta('wait').kind, 'wait');
  assert.equal(toolMeta('listAgents').kind, 'query');
  assert.equal(toolMeta('made_up_tool').label, 'made_up_tool');
});

test('statusClass / statusLabel 映射', () => {
  assert.equal(statusClass('completed'), 'ok');
  assert.equal(statusClass('failed'), 'bad');
  assert.equal(statusClass('interrupted'), 'warn');
  assert.equal(statusClass('inProgress'), 'wait');
  assert.equal(statusLabel('inProgress'), '进行中');
  assert.equal(statusLabel('nope'), 'nope');
});

test('reduceActivity：生命周期推进且不回退', () => {
  let m = reduceActivity(null, { id: '1', kind: 'started', agentThreadId: 't1', agentPath: '/root/a', model: 'm', reasoningEffort: 'high', startedAtMs: 1000 });
  assert.equal(m.status, 'running');
  assert.equal(m.startedAt, 1000);
  assert.equal(m.agentPath, '/root/a');

  m = reduceActivity(m, { id: '2', kind: 'interacted', agentThreadId: 't1' }, 2000);
  assert.equal(m.status, 'running');
  assert.equal(m.lastActiveAt, 2000);

  m = reduceActivity(m, { id: '3', kind: 'completed', agentThreadId: 't1', completedAtMs: 3000 }, 3000);
  assert.equal(m.status, 'completed');
  assert.equal(m.endedAt, 3000);

  const after = reduceActivity(m, { id: '4', kind: 'started', agentThreadId: 't1' }, 4000);
  assert.equal(after.status, 'completed', 'started 不能把已完成成员拉回运行中');

  const interrupted = reduceActivity(m, { id: '5', kind: 'interrupted', agentThreadId: 't1' }, 5000);
  assert.equal(interrupted.status, 'interrupted');
});

test('reduceCollab：用 receiverAgents 命名并合并 agentsStates', () => {
  const members = new Map();
  reduceCollab(members, {
    tool: 'spawnAgent', model: 'm', reasoningEffort: 'high', startedAtMs: 100,
    receiverThreadIds: ['t1'],
    receiverAgents: [{ thread_id: 't1', agent_nickname: 'Leibniz' }],
    agentsStates: { t1: { status: 'pendingInit', message: null } },
  }, 100);
  assert.equal(members.get('t1').name, 'Leibniz');
  assert.equal(members.get('t1').status, 'pendingInit');

  reduceCollab(members, {
    tool: 'wait',
    receiverThreadIds: ['t1'],
    agentsStates: { t1: { status: 'completed', message: '最终答复' } },
  }, 500);
  assert.equal(members.get('t1').status, 'completed');
  assert.equal(members.get('t1').message, '最终答复');

  // 迟到的 running 不能覆盖 completed
  reduceCollab(members, { tool: 'wait', receiverThreadIds: ['t1'], agentsStates: { t1: { status: 'running', message: null } } }, 600);
  assert.equal(members.get('t1').status, 'completed');
});

test('reduceCollab：没有 spawn 卡也能从 receiverThreadIds 建成员', () => {
  const members = new Map();
  reduceCollab(members, { tool: 'wait', receiverThreadIds: ['t9'], agentsStates: {} }, 1);
  assert.equal(members.get('t9').status, 'pendingInit');
  assert.equal(members.get('t9').name, '');
});

test('teamSummary 统计各状态', () => {
  const members = new Map([
    ['a', { status: 'running' }],
    ['b', { status: 'completed' }],
    ['c', { status: 'failed' }],
    ['d', { status: 'interrupted' }],
    ['e', { status: 'pendingInit' }],
  ]);
  assert.deepEqual(teamSummary(members), { total: 5, running: 2, completed: 1, failed: 1, interrupted: 1 });
});

test('sortMembers 按 agentPath 字典序，子级自然靠后', () => {
  const members = new Map([
    ['3', { threadId: '3', agentPath: '/root/b/child' }],
    ['1', { threadId: '1', agentPath: '/root/a' }],
    ['2', { threadId: '2', agentPath: '/root/b' }],
  ]);
  assert.deepEqual(sortMembers(members).map((m) => m.threadId), ['1', '2', '3']);
});

test('durationText 人类可读', () => {
  assert.equal(durationText(0), '');
  assert.equal(durationText(null), '');
  assert.equal(durationText(420), '420ms');
  assert.equal(durationText(3200), '3.2s');
  assert.equal(durationText(65000), '1m 5s');
});

test('reasoningView 区分摘要 / 原文 / 空', () => {
  assert.deepEqual(reasoningView({ summaryText: 'S', contentText: 'C' }), { summary: 'S', content: 'C', hasSummary: true, hasContent: true, empty: false });
  assert.deepEqual(reasoningView({ summaryText: '', contentText: 'C' }), { summary: '', content: 'C', hasSummary: false, hasContent: true, empty: false });
  assert.equal(reasoningView({ summaryText: '  ', contentText: '' }).empty, true);
});

test('isCommentary 识别过程性回答', () => {
  assert.equal(isCommentary('commentary'), true);
  assert.equal(isCommentary('partial_answer'), true);
  assert.equal(isCommentary('final_answer'), false);
  assert.equal(isCommentary(null), false);
});


/* ------------------------------------------------- 任务切换器（规格 §3/§4） */

test('humanizeAgentPath：末段下划线转空格，去掉路径根', () => {
  assert.equal(humanizeAgentPath('/root/count_files'), 'count files');
  assert.equal(humanizeAgentPath('count_files'), 'count files');
  assert.equal(humanizeAgentPath('/root/smoke_a/child'), 'child');
  assert.equal(humanizeAgentPath(''), '');
  assert.equal(humanizeAgentPath(null), '');
});

test('taskTitleOf：prompt 首行 → 昵称 → humanize 路径 → 短 id', () => {
  const base = { name: 'Raman', agentPath: '/root/count_files', threadId: 'abcdef1234' };
  assert.equal(taskTitleOf({ ...base, prompt: '## 统计当前目录的文件数量\n细节' }), '统计当前目录的文件数量');
  assert.equal(taskTitleOf({ ...base, prompt: '- 读取 multi_agent_v2 并发上限' }), '读取 multi_agent_v2 并发上限');
  assert.equal(taskTitleOf({ ...base, prompt: '1. 先跑测试' }), '先跑测试');
  assert.equal(taskTitleOf({ ...base, prompt: '**加粗**开头' }), '加粗开头');
  assert.equal(taskTitleOf({ ...base, prompt: '   ' }), 'Raman');
  assert.equal(taskTitleOf(base), 'Raman');
  assert.equal(taskTitleOf({ agentPath: '/root/count_files', threadId: 'abcdef1234' }), 'count files');
  assert.equal(taskTitleOf({ threadId: 'abcdef1234' }), 'abcdef12');
  assert.equal(taskTitleOf({}), '子智能体');
  assert.equal(taskTitleOf({ prompt: 'x'.repeat(40) }), 'x'.repeat(28) + '…');
});

test('taskStatusOf：五态归并，等待中来自 activeFlags', () => {
  assert.equal(taskStatusOf({ status: 'pendingInit' }), 'pending');
  assert.equal(taskStatusOf({ status: 'running' }), 'running');
  assert.equal(taskStatusOf({ status: 'inProgress' }), 'running');
  assert.equal(taskStatusOf({ status: 'running' }, ['waitingOnApproval']), 'waiting');
  assert.equal(taskStatusOf({ status: 'running' }, ['waitingOnUserInput']), 'waiting');
  assert.equal(taskStatusOf({ status: 'running' }, ['other']), 'running');
  assert.equal(taskStatusOf({ status: 'completed' }, ['waitingOnApproval']), 'done');
  assert.equal(taskStatusOf({ status: 'failed' }), 'failed');
  assert.equal(taskStatusOf({ status: 'errored' }), 'failed');
  assert.equal(taskStatusOf({ status: 'interrupted' }), 'interrupted');
  assert.equal(taskStatusOf({ status: 'shutdown' }), 'interrupted');
  assert.equal(taskStatusOf(null), 'pending');
  assert.equal(taskStatusOf({}), 'running');
});

test('switchSummary：进行中计数与整体语气', () => {
  const m = (status) => ({ status });
  const s1 = switchSummary([m('running'), m('completed')]);
  assert.deepEqual(s1, { total: 2, active: 1, failed: 0, allDone: false, tone: 'live' });
  const s2 = switchSummary([m('completed'), m('failed')]);
  assert.deepEqual(s2, { total: 2, active: 0, failed: 1, allDone: true, tone: 'failed' });
  const s3 = switchSummary([m('completed'), m('interrupted')]);
  assert.deepEqual(s3, { total: 2, active: 0, failed: 0, allDone: true, tone: 'done' });
  assert.deepEqual(switchSummary([]), { total: 0, active: 0, failed: 0, allDone: true, tone: 'done' });
  assert.deepEqual(switchSummary(null), { total: 0, active: 0, failed: 0, allDone: true, tone: 'done' });
});


test('taskStateLabel：五态文案', () => {
  assert.equal(taskStateLabel('pending'), '未开始');
  assert.equal(taskStateLabel('running'), '进行中');
  assert.equal(taskStateLabel('waiting'), '等待中');
  assert.equal(taskStateLabel('done'), '已结束');
  assert.equal(taskStateLabel('failed'), '已结束 · 失败');
  assert.equal(taskStateLabel('interrupted'), '已结束 · 中断');
});

test('reduceCollab：协作卡片的 prompt 落到每个接收者，后续无 prompt 不清空', () => {
  const members = new Map();
  reduceCollab(members, {
    receiverThreadIds: ['a', 'b'],
    prompt: '统计当前目录的文件数量',
    agentsStates: { a: 'pending_init', b: 'pending_init' },
  }, 1);
  assert.equal(members.get('a').prompt, '统计当前目录的文件数量');
  assert.equal(members.get('b').prompt, '统计当前目录的文件数量');
  reduceCollab(members, { receiverThreadIds: ['a'], status: 'inProgress', agentsStates: { a: { status: 'running' } } }, 2);
  assert.equal(members.get('a').prompt, '统计当前目录的文件数量');
  assert.equal(members.get('a').status, 'running');
});


/* ------------------------------------------------- tab 条（规格 topbar-agent-tabs §2/§3） */

test('activeTabOf：回放中指向该子智能体，否则主会话', () => {
  const ms = [{ threadId: 'a' }, { threadId: 'b' }];
  assert.equal(activeTabOf(ms, 'b').kind, 'sub');
  assert.equal(activeTabOf(ms, 'b').threadId, 'b');
  assert.equal(activeTabOf(ms, 'zzz').kind, 'main');   // 线程不在列表里 → 主会话
  assert.equal(activeTabOf(ms, '').kind, 'main');
  assert.equal(activeTabOf(null, 'a').kind, 'main');
  assert.equal(activeTabOf([], 'a').threadId, '');
});

test('tabMemberOf：回放中取当前，否则取最近活跃，缺失时间取第一个', () => {
  const ms = [{ threadId: 'a', lastActiveAt: 5 }, { threadId: 'b', lastActiveAt: 9 }];
  assert.equal(tabMemberOf(ms, '').threadId, 'b');
  assert.equal(tabMemberOf(ms, 'a').threadId, 'a');
  assert.equal(tabMemberOf(ms, 'nope').threadId, 'b');
  assert.equal(tabMemberOf([{ threadId: 'x' }, { threadId: 'y' }], '').threadId, 'x');
  assert.equal(tabMemberOf([], ''), null);
  assert.equal(tabMemberOf(null, 'a'), null);
});

test('restCount：已展示一个时减一，空列表为 0', () => {
  const ms = [{ threadId: 'a' }, { threadId: 'b' }, { threadId: 'c' }];
  assert.equal(restCount(ms, 'b'), 2);
  assert.equal(restCount(ms, ''), 3);
  assert.equal(restCount([{ threadId: 'a' }], 'a'), 0);
  assert.equal(restCount([], 'a'), 0);
  assert.equal(restCount(null, ''), 0);
});


/* ------------------------------------------------- 单 tab 的聚合状态（规格 §3） */

test('aggregateState：running 优先，其次 waiting，都没有为空', () => {
  const m = (status) => ({ status });
  assert.deepEqual(aggregateState([m('running'), m('completed')]), { tone: 'running', running: 1, waiting: 0 });
  assert.deepEqual(aggregateState([m('completed'), m('running'), m('running')]), { tone: 'running', running: 2, waiting: 0 });
  assert.deepEqual(aggregateState([m('completed'), m('pendingInit')]), { tone: 'waiting', running: 0, waiting: 1 });
  assert.deepEqual(aggregateState([]), { tone: '', running: 0, waiting: 0 });
  assert.deepEqual(aggregateState(null), { tone: '', running: 0, waiting: 0 });
});

test('aggregateState：activeFlags 命中等待态时算 waiting', () => {
  const members = [{ status: 'running', activeFlags: ['waitingOnApproval'] }, { status: 'completed' }];
  assert.deepEqual(aggregateState(members), { tone: 'waiting', running: 0, waiting: 1 });
});
