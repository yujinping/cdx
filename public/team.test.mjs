import test from 'node:test';
import assert from 'node:assert/strict';

import {
  camel, normalizeAgentsStates, normalizeThreadItem, isTeamItem,
  agentDisplayName, agentDepth, toolMeta, statusClass, statusLabel,
  reduceActivity, reduceCollab, teamSummary, sortMembers, durationText,
  reasoningView, isCommentary,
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
