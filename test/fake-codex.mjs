#!/usr/bin/env node
/* Minimal fake `codex app-server` used by the integration test. */
import fs from 'node:fs';

const LOG = process.env.FAKE_LOG || '';
const log = (obj) => { if (LOG) fs.appendFileSync(LOG, JSON.stringify(obj) + '\n'); };
const send = (obj) => process.stdout.write(JSON.stringify(obj) + '\n');
const cwd = process.env.CODEX_WEB_CWD || '/tmp';

let seq = 1;
let turnSeq = 0;
let activeTurn = null;
const threads = [{
  id: 't1',
  sessionId: 's1',
  name: '演示会话',
  preview: '演示会话',
  cwd,
  createdAt: 1700000000,
  updatedAt: 1700000100,
  status: { type: 'idle' },
  turns: [],
  modelProvider: 'fake',
  cliVersion: 'fake',
  source: 'appServer',
  ephemeral: false,
  projectId: null,
  path: null,
}];

function threadById(id) { return threads.find((t) => t.id === id) || threads[0]; }

function reply(id, result) { send({ id, result }); }

function notify(method, params) { send({ method, params }); }

function handle(msg) {
  log(msg);

  // Response to a request this fake server initiated (e.g. approval).
  if (msg.id !== undefined && !msg.method) {
    if (msg.id >= 900 && activeTurn) {
      const turn = activeTurn;
      activeTurn = null;
      notify('turn/completed', {
        threadId: turn.threadId,
        turn: {
          id: turn.id,
          status: 'completed',
          items: turn.items,
        },
      });
    }
    return;
  }

  switch (msg.method) {
    case 'initialize':
      return reply(msg.id, {
        userAgent: 'fake-codex/1.0',
        codexHome: process.env.CODEX_HOME || '/tmp/codex-home',
        platformFamily: 'unix',
        platformOs: 'linux',
      });
    case 'model/list':
      return reply(msg.id, {
        data: [{
          id: 'fake-model',
          model: 'fake-model',
          displayName: 'Fake Model',
          description: 'fake model for tests',
          hidden: false,
          isDefault: true,
          defaultReasoningEffort: 'low',
          supportedReasoningEfforts: [{ reasoningEffort: 'low' }, { reasoningEffort: 'high' }],
        }],
      });
    case 'config/read':
      return reply(msg.id, { config: { model: 'fake-model', model_provider: 'fake' } });
    case 'account/read':
      return reply(msg.id, {
        account: { type: 'chatgpt', email: 'test@example.com', planType: 'plus', workspaceName: null },
        requiresOpenaiAuth: false,
      });
    case 'account/rateLimits/read':
      return reply(msg.id, { rateLimits: { planType: 'plus', primary: { usedPercent: 12, windowDurationMins: 300 } } });
    case 'thread/list':
      return reply(msg.id, {
        data: threads.filter((t) => !t.archived || msg.params?.archived),
        nextCursor: null,
        backwardsCursor: null,
        readStates: {},
      });
    case 'thread/read':
    case 'thread/resume': {
      const t = threadById(msg.params.threadId);
      return reply(msg.id, {
        thread: t,
        model: 'fake-model',
        approvalPolicy: 'on-request',
        sandbox: 'workspace-write',
        cwd: t.cwd,
        reasoningEffort: 'low',
      });
    }
    case 'thread/turns/list': {
      const t = threadById(msg.params.threadId);
      return reply(msg.id, { data: t.turns || [], nextCursor: null, backwardsCursor: null });
    }
    case 'thread/items/list': {
      const t = threadById(msg.params.threadId);
      const entries = [];
      for (const turn of t.turns || []) for (const item of turn.items || []) entries.push({ turnId: turn.id, item });
      return reply(msg.id, { data: entries, nextCursor: null, backwardsCursor: null });
    }
    case 'thread/start': {
      const id = `t${++seq}`;
      const t = {
        ...threads[0],
        id,
        sessionId: `s${seq}`,
        name: null,
        preview: '',
        turns: [],
        createdAt: 1700000200,
        updatedAt: 1700000200,
        status: { type: 'idle' },
      };
      threads.unshift(t);
      return reply(msg.id, { thread: t });
    }
    case 'thread/name/set': {
      threadById(msg.params.threadId).name = msg.params.name;
      notify('thread/name/updated', { threadId: msg.params.threadId, threadName: msg.params.name });
      return reply(msg.id, {});
    }
    case 'thread/archive': {
      threadById(msg.params.threadId).archived = true;
      notify('thread/archived', { threadId: msg.params.threadId });
      return reply(msg.id, {});
    }
    case 'thread/unarchive': {
      threadById(msg.params.threadId).archived = false;
      notify('thread/unarchived', { threadId: msg.params.threadId });
      return reply(msg.id, {});
    }
    case 'thread/delete': {
      const i = threads.findIndex((t) => t.id === msg.params.threadId);
      if (i >= 0) threads.splice(i, 1);
      notify('thread/deleted', { threadId: msg.params.threadId });
      return reply(msg.id, {});
    }
    case 'thread/fork': {
      const src = threadById(msg.params.threadId);
      const t = { ...src, id: `t${++seq}`, name: `${src.name || '会话'} (fork)`, turns: [...src.turns] };
      threads.unshift(t);
      return reply(msg.id, { thread: t });
    }
    case 'thread/compact/start': {
      notify('thread/compacted', { threadId: msg.params.threadId, turnId: 'compact-1' });
      return reply(msg.id, {});
    }
    case 'turn/start': {
      const t = threadById(msg.params.threadId);
      const turnId = `turn-${++turnSeq}`;
      const items = [];
      for (const input of msg.params.input || []) {
        if (input.type === 'text') {
          const item = { id: `user-${turnSeq}`, type: 'userMessage', content: [{ type: 'text', text: input.text }] };
          items.push(item);
          t.turns.push({ id: turnId, status: 'completed', items: [item] });
        }
      }
      t.status = { type: 'active', activeFlags: [] };
      notify('turn/started', { threadId: t.id, turn: { id: turnId, status: 'inProgress', items: [] } });
      const agent = { id: `agent-${turnSeq}`, type: 'agentMessage', text: '' };
      notify('item/started', { threadId: t.id, turnId, item: agent, startedAtMs: Date.now() });
      notify('item/agentMessage/delta', { threadId: t.id, turnId, itemId: agent.id, delta: 'hello ' });
      notify('item/agentMessage/delta', { threadId: t.id, turnId, itemId: agent.id, delta: 'world' });
      notify('thread/tokenUsage/updated', {
        threadId: t.id,
        turnId,
        tokenUsage: { last: { totalTokens: 12, inputTokens: 8, cachedInputTokens: 0, outputTokens: 4, reasoningOutputTokens: 0 }, total: { totalTokens: 12, inputTokens: 8, cachedInputTokens: 0, outputTokens: 4, reasoningOutputTokens: 0 }, modelContextWindow: 100000 },
      });
      reply(msg.id, { turn: { id: turnId, status: 'inProgress', items: [] } });
      activeTurn = { id: turnId, threadId: t.id, items: [{ ...agent, text: 'hello world' }] };
      setTimeout(() => {
        notify('item/completed', { threadId: t.id, turnId, item: { ...agent, text: 'hello world' } });
        send({
          id: 900,
          method: 'item/commandExecution/requestApproval',
          params: {
            threadId: t.id,
            turnId,
            itemId: `cmd-${turnSeq}`,
            startedAtMs: Date.now(),
            command: 'rm -rf /tmp/codex-web-test-danger',
            cwd: t.cwd,
            reason: '清理测试目录',
            proposedExecpolicyAmendment: ['rm', '-rf'],
          },
        });
      }, 60);
      return;
    }
    case 'turn/interrupt': {
      activeTurn = null;
      const t = threadById(msg.params.threadId);
      t.status = { type: 'idle' };
      notify('turn/completed', { threadId: t.id, turn: { id: msg.params.turnId, status: 'interrupted', items: [] } });
      return reply(msg.id, {});
    }
    default:
      return reply(msg.id, {});
  }
}

let buf = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', (chunk) => {
  buf += chunk;
  let i;
  while ((i = buf.indexOf('\n')) >= 0) {
    const line = buf.slice(0, i).trim();
    buf = buf.slice(i + 1);
    if (!line) continue;
    try { handle(JSON.parse(line)); } catch (err) { log({ error: err.message, line: line.slice(0, 200) }); }
  }
});
