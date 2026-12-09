// 子智能体（团队）相关协议归一化与状态归并。
// 这里只放纯函数，不碰 DOM，便于 `node --test` 直接单测。

export const TEAM_ITEM_TYPES = new Set(['collabAgentToolCall', 'subAgentActivity']);

/** snake_case / PascalCase → camelCase；已是 camelCase 的原样返回。 */
export function camel(v) {
  if (typeof v !== 'string' || !v) return '';
  const s = v.replace(/_([a-zA-Z0-9])/g, (_, c) => c.toUpperCase());
  return s.charAt(0).toLowerCase() + s.slice(1);
}

/**
 * agentsStates 历史上出现过三种序列化：
 *   "pending_init"                        （枚举字符串）
 *   {status:"running", message:null}      （app-server v2）
 *   {completed:"最终回复…"} / {errored:"…"} （核心记录）
 * 统一成 {status, message}。
 */
export function normalizeAgentsStates(raw) {
  const out = {};
  if (!raw || typeof raw !== 'object') return out;
  for (const [threadId, value] of Object.entries(raw)) {
    if (!threadId) continue;
    if (value == null) { out[threadId] = { status: 'pendingInit', message: null }; continue; }
    if (typeof value === 'string') { out[threadId] = { status: camel(value), message: null }; continue; }
    if (typeof value === 'object') {
      if (value.status != null) {
        out[threadId] = {
          status: camel(String(value.status)),
          message: value.message == null ? null : String(value.message),
        };
        continue;
      }
      const [kind, text] = Object.entries(value)[0] || [];
      if (kind) out[threadId] = { status: camel(String(kind)), message: text == null ? null : String(text) };
      else out[threadId] = { status: 'pendingInit', message: null };
    }
  }
  return out;
}

/** 把核心记录（snake_case / PascalCase）与 v2（camelCase）都抹平成同一种形状。 */
export function normalizeThreadItem(raw) {
  if (!raw || typeof raw !== 'object') return raw;
  const type = camel(String(raw.type || ''));
  const item = { ...raw, type };
  if (type === 'collabAgentToolCall') {
    item.tool = camel(String(raw.tool || ''));
    item.status = camel(String(raw.status || ''));
    item.senderThreadId = raw.senderThreadId || raw.sender_thread_id || '';
    item.receiverThreadIds = raw.receiverThreadIds || raw.receiver_thread_ids || [];
    item.receiverAgents = raw.receiverAgents || raw.receiver_agents || [];
    item.agentsStates = normalizeAgentsStates(raw.agentsStates || raw.agents_states);
    item.reasoningEffort = raw.reasoningEffort || raw.reasoning_effort || null;
    item.startedAtMs = raw.startedAtMs ?? raw.started_at_ms ?? null;
    item.completedAtMs = raw.completedAtMs ?? raw.completed_at_ms ?? null;
  } else if (type === 'subAgentActivity') {
    item.kind = camel(String(raw.kind || ''));
    item.agentThreadId = raw.agentThreadId || raw.agent_thread_id || '';
    item.agentPath = raw.agentPath || raw.agent_path || '';
    item.reasoningEffort = raw.reasoningEffort || raw.reasoning_effort || null;
    item.startedAtMs = raw.startedAtMs ?? raw.started_at_ms ?? null;
    item.completedAtMs = raw.completedAtMs ?? raw.completed_at_ms ?? null;
  }
  return item;
}

export function isTeamItem(item) {
  return !!item && TEAM_ITEM_TYPES.has(item.type);
}

/** 成员展示名：昵称 → agentPath 末段 → 线程短 id。 */
export function agentDisplayName({ nickname, agentPath, threadId } = {}) {
  if (nickname) return String(nickname);
  const segs = String(agentPath || '').split('/').filter(Boolean);
  if (segs.length) return segs[segs.length - 1];
  return threadId ? String(threadId).slice(0, 8) : '子智能体';
}

/** /root/smoke_a → 0；/root/smoke_a/child → 1。 */
export function agentDepth(agentPath) {
  const segs = String(agentPath || '').split('/').filter(Boolean);
  return Math.max(0, segs.length - 2);
}

const TOOL_META = {
  spawnAgent: { label: '派生', icon: '＋', kind: 'action' },
  followupTask: { label: '追加任务', icon: '↻', kind: 'action' },
  sendMessage: { label: '发送消息', icon: '✉', kind: 'action' },
  sendInput: { label: '补充输入', icon: '⌨', kind: 'action' },
  resumeAgent: { label: '恢复', icon: '▶', kind: 'action' },
  interruptAgent: { label: '中断', icon: '⏹', kind: 'action' },
  closeAgent: { label: '结束', icon: '✕', kind: 'action' },
  wait: { label: '等待', icon: '⏳', kind: 'wait' },
  listAgents: { label: '团队成员', icon: '≡', kind: 'query' },
};

export function toolMeta(tool) {
  return TOOL_META[camel(String(tool || ''))] || { label: tool || '协作调用', icon: '⋯', kind: 'action' };
}

const TERMINAL = new Set(['completed', 'failed', 'interrupted', 'errored', 'shutdown', 'notFound']);

export function isTerminalStatus(status) {
  return TERMINAL.has(status);
}

export function statusClass(status) {
  const s = camel(String(status || ''));
  if (s === 'completed') return 'ok';
  if (s === 'failed' || s === 'errored') return 'bad';
  if (s === 'interrupted' || s === 'shutdown') return 'warn';
  if (s === 'inProgress' || s === 'running' || s === 'pendingInit') return 'wait';
  return '';
}

export function statusLabel(status) {
  const s = camel(String(status || ''));
  return {
    inProgress: '进行中',
    pendingInit: '准备中',
    running: '运行中',
    completed: '完成',
    failed: '失败',
    errored: '出错',
    interrupted: '已中断',
    shutdown: '已关闭',
    notFound: '未找到',
  }[s] || (s || '未知');
}

export function memberStatusLabel(status) {
  const s = camel(String(status || ''));
  return {
    running: '运行中',
    pendingInit: '准备中',
    interacted: '活动中',
    completed: '完成',
    failed: '失败',
    errored: '出错',
    interrupted: '已中断',
    shutdown: '已关闭',
    notFound: '未找到',
  }[s] || (s || '运行中');
}

/**
 * 用一条 subAgentActivity 更新成员状态。
 * 返回新的成员对象；terminal 状态不会被 started/interacted 回退。
 */
export function reduceActivity(prev, item, now = 0) {
  const threadId = item.agentThreadId || prev?.threadId || '';
  if (!threadId) return prev || null;
  const base = prev || {
    threadId,
    agentPath: '',
    name: '',
    status: 'running',
    model: null,
    reasoningEffort: null,
    startedAt: 0,
    endedAt: 0,
    lastActiveAt: 0,
    message: null,
  };
  const member = { ...base, threadId };
  if (item.agentPath) member.agentPath = item.agentPath;
  if (item.model) member.model = item.model;
  if (item.reasoningEffort) member.reasoningEffort = item.reasoningEffort;
  const kind = camel(String(item.kind || ''));
  // started 事件的时间戳才是成员开始时间；completed 事件自带的时间是完成时间，
  // 不能覆盖 startedAt，否则成员耗时会永远是 0。
  if (kind === 'started' && item.startedAtMs) member.startedAt = item.startedAtMs;
  else if (!member.startedAt && (item.startedAtMs || now)) member.startedAt = item.startedAtMs || now;

  if (kind === 'started') {
    if (!isTerminalStatus(member.status)) member.status = 'running';
    member.endedAt = 0;
  } else if (kind === 'interacted') {
    if (!isTerminalStatus(member.status)) member.status = 'running';
  } else if (kind === 'completed') {
    member.status = 'completed';
    member.endedAt = item.completedAtMs || item.startedAtMs || now || 0;
  } else if (kind === 'interrupted') {
    member.status = 'interrupted';
    member.endedAt = item.completedAtMs || item.startedAtMs || now || 0;
  }
  if (now) member.lastActiveAt = now;
  return member;
}

/** 用一条 collabAgentToolCall 的 agentsStates / receiverAgents 补齐成员。 */
export function reduceCollab(members, item, now = 0) {
  const nicknames = new Map();
  for (const ref of item.receiverAgents || []) {
    const tid = ref.threadId || ref.thread_id;
    const nick = ref.agentNickname || ref.agent_nickname;
    if (tid && nick) nicknames.set(tid, nick);
  }
  const ids = new Set([
    ...(item.receiverThreadIds || []),
    ...Object.keys(item.agentsStates || {}),
  ]);
  for (const threadId of ids) {
    if (!threadId) continue;
    const prev = members.get(threadId);
    const state = item.agentsStates?.[threadId];
    const member = prev ? { ...prev } : {
      threadId,
      agentPath: '',
      name: nicknames.get(threadId) || '',
      status: 'pendingInit',
      model: item.model || null,
      reasoningEffort: item.reasoningEffort || null,
      startedAt: item.startedAtMs || now || 0,
      endedAt: 0,
      lastActiveAt: now || 0,
      message: null,
    };
    if (nicknames.get(threadId)) member.name = nicknames.get(threadId);
    if (state?.status) {
      // 活动事件比 agentsStates 更贴近真实生命周期：只在状态可推进时覆盖。
      const next = state.status;
      if (!prev || !isTerminalStatus(prev.status) || isTerminalStatus(next)) member.status = next;
      if (state.message) member.message = state.message;
      if (isTerminalStatus(next) && !member.endedAt) member.endedAt = item.completedAtMs || item.startedAtMs || now || 0;
    }
    if (!member.startedAt && (item.startedAtMs || now)) member.startedAt = item.startedAtMs || now;
    members.set(threadId, member);
  }
  // 协作卡片上的任务描述落到每个接收者：子线程记录里没有 spawn prompt，
  // 任务切换器的标题只能从这里取（规格 task-switcher §4）。
  if (item.prompt) {
    for (const threadId of ids) {
      const m = members.get(threadId);
      if (m) m.prompt = String(item.prompt);
    }
  }
  return members;
}

/** 团队汇总：总数与各状态计数。 */
export function teamSummary(members) {
  const list = [...members.values()];
  const count = (fn) => list.filter(fn).length;
  return {
    total: list.length,
    running: count((m) => m.status === 'running' || m.status === 'pendingInit'),
    completed: count((m) => m.status === 'completed'),
    failed: count((m) => m.status === 'failed' || m.status === 'errored'),
    interrupted: count((m) => m.status === 'interrupted' || m.status === 'shutdown'),
  };
}

/** 成员排序：先按 agentPath（同层同名相邻），再按线程 id 保持稳定。 */
export function sortMembers(members) {
  return [...members.values()].sort((a, b) => {
    const pa = a.agentPath || '';
    const pb = b.agentPath || '';
    if (pa !== pb) return pa < pb ? -1 : 1;
    return String(a.threadId) < String(b.threadId) ? -1 : 1;
  });
}

export function durationText(ms) {
  const n = Number(ms);
  if (!Number.isFinite(n) || n <= 0) return '';
  if (n < 1000) return `${Math.round(n)}ms`;
  if (n < 60000) return `${(n / 1000).toFixed(1)}s`;
  const m = Math.floor(n / 60000);
  const s = Math.round((n % 60000) / 1000);
  return `${m}m${s ? ` ${s}s` : ''}`;
}

/** 思考项拆成「摘要 / 原始思维链」两段，供 UI 决定标题与分段。 */
export function reasoningView(item) {
  const summary = String(item?.summaryText ?? '').trim();
  const content = String(item?.contentText ?? '').trim();
  return { summary, content, hasSummary: !!summary, hasContent: !!content, empty: !summary && !content };
}

/** 过程性回答：只做视觉降级，不改变流式与 markdown 渲染。 */
export function isCommentary(phase) {
  const p = camel(String(phase || ''));
  return p === 'commentary' || p === 'partialAnswer';
}

/** 从 agentsStates 里取某个成员的最终回报文本。 */
export function memberMessage(members, threadId) {
  return members.get(threadId)?.message || '';
}


/* ------------------------------------------------- 任务切换器（规格 §3/§4） */

/** 任务标题长度上限（含省略号前的内容）。 */
export const TASK_TITLE_MAX = 28;

/** `/root/count_files` → `count files`。 */
export function humanizeAgentPath(agentPath) {
  const segs = String(agentPath || '').split('/').filter(Boolean);
  const last = segs.length ? segs[segs.length - 1] : '';
  return last.replace(/_/g, ' ').trim();
}

function stripTitleMarks(line) {
  return String(line || '')
    .replace(/^#{1,6}\s*/, '')
    .replace(/^[>\-*+]\s+/, '')
    .replace(/^\d+[.)]\s+/, '')
    .replace(/\*\*|__|`/g, '')
    .trim();
}

/** 任务标题：prompt 首行 → 昵称 → agentPath 末段 humanize → 线程短 id。 */
export function taskTitleOf(member, fallback = '') {
  const m = member || {};
  const first = String(m.prompt || '').split('\n').map((l) => l.trim()).find(Boolean) || '';
  let title = first ? stripTitleMarks(first) : '';
  if (!title && m.name) title = String(m.name).trim();
  if (!title) title = humanizeAgentPath(m.agentPath);
  if (!title && m.threadId) title = String(m.threadId).slice(0, 8);
  if (!title) title = fallback || '子智能体';
  return title.length > TASK_TITLE_MAX ? title.slice(0, TASK_TITLE_MAX) + '…' : title;
}

/** 五态归并：pending / running / waiting / done / failed / interrupted。
 *  waiting 只在子线程真的在等审批或输入时出现（来自 thread.status.activeFlags）。 */
export function taskStatusOf(member, flags) {
  if (!member) return 'pending';
  const s = camel(String(member.status || ''));
  if (s === 'pendingInit' || s === 'pending') return 'pending';
  if (s === 'completed') return 'done';
  if (s === 'failed' || s === 'errored' || s === 'notFound') return 'failed';
  if (s === 'interrupted' || s === 'shutdown') return 'interrupted';
  const list = Array.isArray(flags) ? flags : [];
  if (list.includes('waitingOnApproval') || list.includes('waitingOnUserInput')) return 'waiting';
  return 'running';
}

/** 状态展示词（文字 + 颜色双编码，颜色在 CSS 里按 data-state 给）。 */
export function taskStateLabel(state) {
  return ({
    pending: '未开始',
    running: '进行中',
    waiting: '等待中',
    done: '已结束',
    failed: '已结束 · 失败',
    interrupted: '已结束 · 中断',
  })[state] || '进行中';
}

/** 触发器汇总：进行中数量、失败数量与整体语气（live / failed / done）。 */
export function switchSummary(members) {
  const list = Array.isArray(members) ? members : [];
  let active = 0;
  let failed = 0;
  for (const m of list) {
    const st = taskStatusOf(m, m && m.activeFlags);
    if (st === 'running' || st === 'waiting' || st === 'pending') active++;
    else if (st === 'failed') failed++;
  }
  return {
    total: list.length,
    active,
    failed,
    allDone: active === 0,
    tone: active > 0 ? 'live' : (failed > 0 ? 'failed' : 'done'),
  };
}


/* ------------------------------------------------- 顶栏 tab 条（规格 §2/§3） */

/** 当前 view 代表谁：回放中点某个存在的子智能体，否则主会话。 */
export function activeTabOf(members, viewedThreadId) {
  const list = Array.isArray(members) ? members : [];
  if (viewedThreadId) {
    const m = list.find((x) => x && x.threadId === viewedThreadId);
    if (m) return { kind: 'sub', threadId: m.threadId, member: m };
  }
  return { kind: 'main', threadId: '' };
}

/** 右侧那个 tab 展示谁：回放中是当前，否则最近活跃；空列表为 null。 */
export function tabMemberOf(members, viewedThreadId) {
  const list = (Array.isArray(members) ? members : []).filter(Boolean);
  if (!list.length) return null;
  if (viewedThreadId) {
    const m = list.find((x) => x.threadId === viewedThreadId);
    if (m) return m;
  }
  let best = list[0];
  for (const m of list) {
    if ((Number(m.lastActiveAt) || 0) > (Number(best.lastActiveAt) || 0)) best = m;
  }
  return best;
}

/** 没显示在 tab 上的子智能体数量（`+N`）；已展示一个时减一。 */
export function restCount(members, shownThreadId) {
  const list = Array.isArray(members) ? members : [];
  if (!list.length) return 0;
  return Math.max(0, list.length - (shownThreadId ? 1 : 0));
}


/** 单 tab 的聚合状态：任一在跑显示 running，否则有等待显示 waiting。 */
export function aggregateState(members) {
  const list = Array.isArray(members) ? members : [];
  let running = 0;
  let waiting = 0;
  for (const m of list) {
    const st = taskStatusOf(m, m && m.activeFlags);
    if (st === 'running') running++;
    // 还没启动的（pending）也算「有待处理任务」，否则 tab 上完全没有提示
    else if (st === 'waiting' || st === 'pending') waiting++;
  }
  if (running) return { tone: 'running', running, waiting };
  if (waiting) return { tone: 'waiting', running: 0, waiting };
  return { tone: '', running: 0, waiting: 0 };
}
